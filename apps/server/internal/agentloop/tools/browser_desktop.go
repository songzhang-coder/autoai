package tools

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"autoai/agent/internal/desktop"

	"github.com/gorilla/websocket"
)

// 工作空间有头 Chromium 的 CDP 操作（docker 本机口或桌面客户端中继）。

type browserObserveTool struct{}
type browserActTool struct{}
type browserCloseTool struct{}

func (browserObserveTool) Name() string { return "BrowserObserve" }
func (browserObserveTool) Description() string {
	return "Read interactive accessibility refs (e1..) across the page and its visible iframes (iframe refs carry `frame`), plus a viewport screenshot (`screenshot` gives its pixel size) from Chromium via CDP (optional deviceId from ListTerminals; default session-bound)."
}
func (browserObserveTool) InputSchema() map[string]any {
	return withDeviceIdProp(objectSchema(map[string]any{}, nil))
}
func (browserObserveTool) ConcurrencySafe() bool { return false }
func (browserObserveTool) ReadOnly() bool        { return true }
func (t browserObserveTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	return browserCall(ctx, tc, "observe", input)
}

func (browserActTool) Name() string { return "BrowserAct" }
func (browserActTool) Description() string {
	return "One page action via CDP (optional deviceId from ListTerminals; default session-bound): click(ref | x,y in latest screenshot pixels) / type(text,+ref) / press(key) / scroll(dy,+ref) / upload(ref, files) / eval(script: JS expression, promises awaited, JSON value returned as `value`; runs in the frame of `ref` when given, else the top page). Then re-observe."
}
func (browserActTool) InputSchema() map[string]any {
	return withDeviceIdProp(objectSchema(map[string]any{
		"action": map[string]any{"type": "string", "enum": []any{"click", "type", "press", "scroll", "upload", "eval"}},
		"script": map[string]any{"type": "string", "description": "eval: JS expression; evaluated in the frame of ref when given, else the top page"},
		"ref":    map[string]any{"type": "string", "description": "ref from the latest observe"},
		"x":      map[string]any{"type": "number", "description": "pixel x in the latest screenshot"},
		"y":      map[string]any{"type": "number", "description": "pixel y in the latest screenshot"},
		"text":   map[string]any{"type": "string"},
		"key":    map[string]any{"type": "string"},
		"dy":     map[string]any{"type": "number"},
		"files":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "upload: absolute file paths on the target workspace to set on the file input"},
	}, []string{"action"}))
}
func (browserActTool) ConcurrencySafe() bool { return false }
func (browserActTool) ReadOnly() bool        { return false }
func (t browserActTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	return browserCall(ctx, tc, "act", input)
}

func (browserCloseTool) Name() string { return "BrowserClose" }
func (browserCloseTool) Description() string {
	return "Drop this session's CDP attachment for the target device (optional deviceId; omit drops all attachments for the chat session). Does not kill the browser window."
}
func (browserCloseTool) InputSchema() map[string]any {
	return withDeviceIdProp(objectSchema(map[string]any{}, nil))
}
func (browserCloseTool) ConcurrencySafe() bool { return false }
func (browserCloseTool) ReadOnly() bool        { return false }
func (t browserCloseTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	_ = ctx
	sid := ""
	if tc != nil {
		sid = strings.TrimSpace(tc.SessionID)
	}
	if id := stringInput(input, "deviceId"); id != "" {
		browserDropSessionKey(browserSessionKey(sid, id))
	} else {
		browserDropAllForSession(sid)
	}
	return Result{Content: jsonResult(map[string]any{"ok": true, "acted": true})}
}

var browserInteractive = map[string]struct{}{
	"button": {}, "link": {}, "textbox": {}, "searchbox": {}, "combobox": {},
	"listbox": {}, "option": {}, "checkbox": {}, "radio": {}, "switch": {},
	"tab": {}, "menuitem": {}, "slider": {}, "spinbutton": {}, "treeitem": {},
}

// browserRef 一个可交互节点；坐标为顶层视口 CSS 像素。
type browserRef struct {
	X, Y, W, H float64
	HasBox     bool
	Session    string
	FrameID    string
	Subframe   bool
	// BackendNodeID 是该节点在 DOM 树里的 backend id，供 DOM.setFileInputFiles 等按节点操作。
	BackendNodeID int
}

const (
	browserMaxRefs     = 120
	browserShotMaxEdge = 1024.0
)

type browserSess struct {
	mu        sync.Mutex // 一次 Browser* 工具调用
	framesMu  sync.Mutex // iframe 树（读循环事件 vs observe）
	writeMu   sync.Mutex // 只护 WriteMessage；Close 在锁外
	closed    atomic.Bool
	port      int
	ws        cdpConn
	nextID    atomic.Int64
	replyMu   sync.Mutex
	pending   map[int64]chan cdpReply
	targets   map[string]*browserTarget
	contexts  map[browserFrameKey]int
	refs      map[string]browserRef
	view      browserView
	shotScale float64
	lastURL   string
}

var errCDPClosed = errors.New("cdp closed")

// cdpConn CDP WebSocket 读写面（本机 gorilla 或客户端中继）。
type cdpConn interface {
	WriteMessage(messageType int, data []byte) error
	ReadMessage() (messageType int, p []byte, err error)
	Close() error
}

// cdpAccess 访问 Chromium debugging 口的 HTTP/WS。
type cdpAccess struct {
	httpDo func(ctx context.Context, method, path string) (status int, body []byte, err error)
	dialWS func(ctx context.Context, wsURL string) (cdpConn, error)
}

type clientCDP interface {
	CDPHTTP(ctx context.Context, method, path string) (int, []byte, error)
	CDPWDDial(ctx context.Context, wsURL string) (*desktop.CDPBridgeConn, error)
}

type cdpReply struct {
	result map[string]any
	err    error
}

var browserSessions sync.Map // sessionID\0deviceID -> *browserSess

// browserSessionKey 按聊天会话 + 目标设备隔离 CDP 附着。
func browserSessionKey(agentSession, deviceID string) string {
	agentSession = strings.TrimSpace(agentSession)
	if agentSession == "" {
		agentSession = "_anon"
	}
	return agentSession + "\x00" + strings.TrimSpace(deviceID)
}

func browserDropSessionKey(key string) {
	key = strings.TrimSpace(key)
	if key == "" {
		return
	}
	if v, ok := browserSessions.LoadAndDelete(key); ok {
		if s, _ := v.(*browserSess); s != nil {
			s.close()
		}
	}
}

// browserDropAllForSession 断开该聊天会话下全部设备的 CDP 附着。
func browserDropAllForSession(agentSession string) {
	agentSession = strings.TrimSpace(agentSession)
	if agentSession == "" {
		return
	}
	prefix := agentSession + "\x00"
	browserSessions.Range(func(k, v any) bool {
		key, _ := k.(string)
		if key == agentSession || strings.HasPrefix(key, prefix) {
			browserSessions.Delete(k)
			if s, _ := v.(*browserSess); s != nil {
				s.close()
			}
		}
		return true
	})
}

// BrowserOnSessionDetach 会话 detach 时断开全部 CDP 附着。
func BrowserOnSessionDetach(sessionID string) {
	browserDropAllForSession(sessionID)
}

func browserCall(ctx context.Context, tc *Context, op string, input map[string]any) Result {
	desk, release, fail := resolveDesktop(ctx, tc, input, "cdp")
	if fail.IsError {
		return fail
	}
	defer release()
	port, err := desk.EnsureCDP(ctx)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	access, err := cdpAccessFor(desk, port)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	sid := ""
	if tc != nil {
		sid = strings.TrimSpace(tc.SessionID)
	}
	if sid == "" {
		sid = "_anon"
	}
	key := browserSessionKey(sid, desk.DeviceID())
	s, err := browserEnsure(ctx, key, port, access)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	switch op {
	case "navigate":
		url := strings.TrimSpace(stringFromAny(input["url"]))
		if url == "" {
			return Result{Content: "url is required", IsError: true}
		}
		if _, err := s.send(ctx, "Page.navigate", map[string]any{"url": url}); err != nil {
			return Result{Content: err.Error(), IsError: true}
		}
		_ = s.bringToFront(ctx)
		if err := s.waitReady(ctx); err != nil {
			return Result{Content: err.Error(), IsError: true}
		}
	case "observe":
		// fall through to observe+shot
	case "act":
		if strings.EqualFold(strings.TrimSpace(stringFromAny(input["action"])), "eval") {
			return s.eval(ctx, stringFromAny(input["script"]), strings.TrimSpace(stringFromAny(input["ref"])))
		}
		if err := s.doAct(ctx, input); err != nil {
			return Result{Content: err.Error(), IsError: true}
		}
		time.Sleep(300 * time.Millisecond)
	default:
		return Result{Content: "unknown browser op", IsError: true}
	}

	obs, err := s.observe(ctx)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	shot, shotErr := s.screenshot(ctx)
	out := map[string]any{
		"acted": true,
		"url":   obs.url,
		"text":  obs.text,
		"refs":  obs.refsOut,
	}
	if shotErr != nil {
		out["shotError"] = shotErr.Error()
	} else {
		out["screenshot"] = map[string]any{"width": shot.width, "height": shot.height}
	}
	res := Result{Content: jsonResult(out)}
	if shotErr == nil && shot.base64 != "" {
		res.Images = []ImageBlob{{MIME: shot.mime, Base64: shot.base64}}
	}
	return res
}

// cdpAccessFor 按桌面种类构造 CDP HTTP/WS 访问面（本机直连或设备中继）。
func cdpAccessFor(desk desktop.Desktop, port int) (cdpAccess, error) {
	if port <= 0 {
		return cdpAccess{}, fmt.Errorf("chromium CDP port missing")
	}
	if relay, ok := desk.(clientCDP); ok {
		return cdpAccess{
			httpDo: func(ctx context.Context, method, path string) (int, []byte, error) {
				return relay.CDPHTTP(ctx, method, path)
			},
			dialWS: func(ctx context.Context, wsURL string) (cdpConn, error) {
				conn, err := relay.CDPWDDial(ctx, wsURL)
				if err != nil {
					return nil, err
				}
				return conn, nil
			},
		}, nil
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	return cdpAccess{
		httpDo: func(ctx context.Context, method, path string) (int, []byte, error) {
			if !strings.HasPrefix(path, "/") {
				path = "/" + path
			}
			req, err := http.NewRequestWithContext(ctx, method, base+path, nil)
			if err != nil {
				return 0, nil, err
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				return 0, nil, err
			}
			defer res.Body.Close()
			body, err := io.ReadAll(res.Body)
			if err != nil {
				return res.StatusCode, nil, err
			}
			return res.StatusCode, body, nil
		},
		dialWS: func(ctx context.Context, wsURL string) (cdpConn, error) {
			dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
			hdr := http.Header{}
			hdr.Set("Origin", base)
			conn, _, err := dialer.DialContext(ctx, wsURL, hdr)
			if err != nil {
				return nil, fmt.Errorf("cdp dial: %w", err)
			}
			return conn, nil
		},
	}, nil
}

// browserEnsure 取得本会话+设备的 CDP 附着：已有存活附着则复用，否则 /json/new 开新页再附着。
// 不附着 Chromium 里已有的其它标签，避免粘到无关或异常页面。
func browserEnsure(ctx context.Context, sessionKey string, port int, access cdpAccess) (*browserSess, error) {
	if v, ok := browserSessions.Load(sessionKey); ok {
		s := v.(*browserSess)
		if s.port == port && s.alive() {
			return s, nil
		}
		browserDropSessionKey(sessionKey)
	}
	if err := browserPing(ctx, access, port); err != nil {
		return nil, err
	}
	pageWS, err := browserNewPageWS(ctx, access)
	if err != nil {
		return nil, err
	}
	conn, err := access.dialWS(ctx, pageWS)
	if err != nil {
		return nil, err
	}
	s, err := browserAttach(ctx, conn, port)
	if err != nil {
		return nil, err
	}
	browserSessions.Store(sessionKey, s)
	return s, nil
}

// browserAttach 在页面 WebSocket 上打开所需 CDP 域，并让 iframe 子会话自动接入。
func browserAttach(ctx context.Context, conn cdpConn, port int) (*browserSess, error) {
	s := &browserSess{
		port:     port,
		ws:       conn,
		pending:  map[int64]chan cdpReply{},
		targets:  map[string]*browserTarget{},
		contexts: map[browserFrameKey]int{},
		refs:     map[string]browserRef{},
	}
	go s.readLoop(conn)
	for _, m := range []string{"Page.enable", "Runtime.enable", "Accessibility.enable", "DOM.enable"} {
		if _, err := s.send(ctx, m, map[string]any{}); err != nil {
			s.close()
			return nil, err
		}
	}
	if _, err := s.send(ctx, "Target.setAutoAttach", browserAutoAttach); err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

// browserPing 确认 Chromium debugging 口可达。
func browserPing(ctx context.Context, access cdpAccess, port int) error {
	status, _, err := access.httpDo(ctx, http.MethodGet, "/json/version")
	if err != nil {
		return fmt.Errorf("chromium CDP not reachable on :%d: %w", port, err)
	}
	if status >= 300 || status <= 0 {
		return fmt.Errorf("chromium CDP :%d status %d", port, status)
	}
	return nil
}

type cdpPage struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

// browserNewPageWS PUT /json/new 开 about:blank，返回其 WebSocket。
func browserNewPageWS(ctx context.Context, access cdpAccess) (string, error) {
	status, body, err := access.httpDo(ctx, http.MethodPut, "/json/new?about:blank")
	if err != nil {
		return "", fmt.Errorf("open page via CDP: %w", err)
	}
	if status >= 300 || status <= 0 {
		return "", fmt.Errorf("open page via CDP: status %d", status)
	}
	var created cdpPage
	if json.Unmarshal(body, &created) != nil || strings.TrimSpace(created.WebSocketDebuggerURL) == "" {
		return "", fmt.Errorf("chromium has no page target")
	}
	return created.WebSocketDebuggerURL, nil
}

func (s *browserSess) alive() bool {
	return s != nil && !s.closed.Load()
}

func (s *browserSess) bringToFront(ctx context.Context) error {
	_, err := s.send(ctx, "Page.bringToFront", map[string]any{})
	return err
}

// waitReady 等到 document.readyState=complete，再留一拍给工作台这类 SPA 画出可点控件。
func (s *browserSess) waitReady(ctx context.Context) error {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		raw, err := s.send(ctx, "Runtime.evaluate", map[string]any{
			"expression":    "document.readyState",
			"returnByValue": true,
		})
		if err == nil {
			if result, _ := raw["result"].(map[string]any); result != nil && stringFromAny(result["value"]) == "complete" {
				time.Sleep(400 * time.Millisecond)
				return nil
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("page did not become ready")
}

func (s *browserSess) close() {
	s.shutdown(errCDPClosed)
}

func (s *browserSess) shutdown(err error) {
	if s == nil || !s.closed.CompareAndSwap(false, true) {
		return
	}
	s.writeMu.Lock()
	ws := s.ws
	s.ws = nil
	s.writeMu.Unlock()
	if ws != nil {
		_ = ws.Close()
	}
	s.failPending(err)
}

func (s *browserSess) write(raw []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.ws == nil {
		return errCDPClosed
	}
	return s.ws.WriteMessage(websocket.TextMessage, raw)
}

func (s *browserSess) failPending(err error) {
	s.replyMu.Lock()
	for id, ch := range s.pending {
		select {
		case ch <- cdpReply{err: err}:
		default:
		}
		delete(s.pending, id)
	}
	s.replyMu.Unlock()
}

func (s *browserSess) readLoop(conn cdpConn) {
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			s.shutdown(fmt.Errorf("cdp read: %w", err))
			return
		}
		var msg struct {
			ID        int64           `json:"id"`
			Error     map[string]any  `json:"error"`
			Result    map[string]any  `json:"result"`
			Method    string          `json:"method"`
			Params    json.RawMessage `json:"params"`
			SessionID string          `json:"sessionId"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		if msg.ID == 0 {
			if msg.Method != "" {
				s.onEvent(msg.SessionID, msg.Method, msg.Params)
			}
			continue
		}
		s.replyMu.Lock()
		ch := s.pending[msg.ID]
		delete(s.pending, msg.ID)
		s.replyMu.Unlock()
		if ch == nil {
			continue
		}
		if msg.Error != nil {
			ch <- cdpReply{err: fmt.Errorf("%v", msg.Error["message"])}
			continue
		}
		ch <- cdpReply{result: msg.Result}
	}
}

// send 发往顶层页面会话。
func (s *browserSess) send(ctx context.Context, method string, params map[string]any) (map[string]any, error) {
	return s.call(ctx, "", method, params)
}

// call 发往指定 flatten 子会话（session 为空即顶层页面）。
func (s *browserSess) call(ctx context.Context, session, method string, params map[string]any) (map[string]any, error) {
	id := s.nextID.Add(1)
	payload := map[string]any{"id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}
	if session != "" {
		payload["sessionId"] = session
	}
	ch := make(chan cdpReply, 1)
	s.replyMu.Lock()
	s.pending[id] = ch
	s.replyMu.Unlock()
	raw, _ := json.Marshal(payload)
	if err := s.write(raw); err != nil {
		s.replyMu.Lock()
		delete(s.pending, id)
		s.replyMu.Unlock()
		return nil, err
	}
	select {
	case <-ctx.Done():
		s.replyMu.Lock()
		delete(s.pending, id)
		s.replyMu.Unlock()
		return nil, ctx.Err()
	case <-time.After(30 * time.Second):
		s.replyMu.Lock()
		delete(s.pending, id)
		s.replyMu.Unlock()
		return nil, fmt.Errorf("cdp timeout %s", method)
	case rep := <-ch:
		return rep.result, rep.err
	}
}

type browserObs struct {
	text    string
	url     string
	refsOut []map[string]any
}

// observe 收集顶层页面与可见 iframe 的可交互节点；iframe 节点仅保留当前确实显示在其中心点的。
func (s *browserSess) observe(ctx context.Context) (browserObs, error) {
	view, err := s.layout(ctx)
	if err != nil {
		return browserObs{}, err
	}
	s.view = view
	scopes, err := s.frameScopes(ctx)
	if err != nil {
		return browserObs{}, err
	}
	refs := map[string]browserRef{}
	lines := make([]string, 0, 40)
	outRefs := make([]map[string]any, 0, 40)
	for i, sc := range scopes {
		if len(refs) >= browserMaxRefs {
			break
		}
		tree, err := s.call(ctx, sc.session, "Accessibility.getFullAXTree", map[string]any{"frameId": sc.frameID})
		if err != nil {
			if i == 0 {
				return browserObs{}, err
			}
			continue
		}
		nodes, _ := tree["nodes"].([]any)
		for _, raw := range nodes {
			if len(refs) >= browserMaxRefs {
				break
			}
			node, _ := raw.(map[string]any)
			if node == nil {
				continue
			}
			role := strings.ToLower(axValue(node["role"]))
			if _, ok := browserInteractive[role]; !ok {
				continue
			}
			var row browserRef
			if id, ok := node["backendDOMNodeId"].(float64); ok {
				row, _ = s.nodeBox(ctx, sc.session, int(id))
				row.BackendNodeID = int(id)
			}
			if row.HasBox {
				row.X += sc.offX
				row.Y += sc.offY
			}
			if i > 0 && !(row.HasBox && s.visible(ctx, sc, view, row.X+row.W/2, row.Y+row.H/2)) {
				continue
			}
			row.Session, row.FrameID, row.Subframe = sc.session, sc.frameID, sc.subframe
			ref := fmt.Sprintf("e%d", len(refs)+1)
			refs[ref] = row
			name := strings.TrimSpace(axValue(node["name"]))
			value := strings.TrimSpace(axValue(node["value"]))
			bits := []string{fmt.Sprintf("[%s]", ref), role}
			if name != "" {
				bits = append(bits, fmt.Sprintf("%q", truncateRunes(strings.ReplaceAll(name, "\n", " "), 80)))
			}
			if value != "" {
				bits = append(bits, "value="+truncateRunes(value, 60))
			}
			entry := map[string]any{"ref": ref, "role": role, "name": name}
			if value != "" {
				entry["value"] = value
			}
			if sc.label != "" {
				bits = append(bits, fmt.Sprintf("frame=%q", truncateRunes(sc.label, 60)))
				entry["frame"] = sc.label
			}
			lines = append(lines, strings.Join(bits, " "))
			outRefs = append(outRefs, entry)
		}
	}
	s.refs = refs
	urlRes, _ := s.send(ctx, "Runtime.evaluate", map[string]any{"expression": "location.href", "returnByValue": true})
	url := s.lastURL
	if result, _ := urlRes["result"].(map[string]any); result != nil {
		if v := stringFromAny(result["value"]); v != "" {
			url = v
		}
	}
	s.lastURL = url
	text := strings.Join(lines, "\n")
	if text == "" {
		text = "(no interactive nodes)"
	}
	return browserObs{text: text, url: url, refsOut: outRefs}, nil
}

func axValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		return stringFromAny(t["value"])
	default:
		return stringFromAny(v)
	}
}

type browserShot struct {
	mime          string
	base64        string
	width, height int
}

// screenshot 截取当前可视视口，长边缩到 browserShotMaxEdge；记录缩放比供坐标点击换算。
// 截图本身保持 scale 1：Chromium 按非 1 的 clip.scale 截图后，紧随的一次点击投不进跨进程 iframe。
func (s *browserSess) screenshot(ctx context.Context) (browserShot, error) {
	v := s.view
	raw, err := s.send(ctx, "Page.captureScreenshot", map[string]any{
		"format": "png",
		"clip":   map[string]any{"x": v.x, "y": v.y, "width": v.w, "height": v.h, "scale": 1},
	})
	if err != nil {
		return browserShot{}, err
	}
	data, err := base64.StdEncoding.DecodeString(stringFromAny(raw["data"]))
	if err != nil {
		return browserShot{}, err
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return browserShot{}, err
	}
	scale := math.Min(1, browserShotMaxEdge/math.Max(v.w, v.h))
	w, h := int(math.Round(v.w*scale)), int(math.Round(v.h*scale))
	var out bytes.Buffer
	if err := jpeg.Encode(&out, browserShrink(img, w, h), &jpeg.Options{Quality: 60}); err != nil {
		return browserShot{}, err
	}
	s.shotScale = float64(w) / v.w
	return browserShot{
		mime:   "image/jpeg",
		base64: base64.StdEncoding.EncodeToString(out.Bytes()),
		width:  w,
		height: h,
	}, nil
}

// browserShrink 按面积平均把图缩放到 w×h（尺寸相同则原样返回）。
func browserShrink(src image.Image, w, h int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw == w && sh == h {
		return src
	}
	rgba := image.NewRGBA(image.Rect(0, 0, sw, sh))
	draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0, y1 := y*sh/h, max((y+1)*sh/h, y*sh/h+1)
		for x := 0; x < w; x++ {
			x0, x1 := x*sw/w, max((x+1)*sw/w, x*sw/w+1)
			var r, g, bl, a, n uint32
			for yy := y0; yy < y1 && yy < sh; yy++ {
				row := rgba.Pix[yy*rgba.Stride:]
				for xx := x0; xx < x1 && xx < sw; xx++ {
					p := row[xx*4 : xx*4+4]
					r, g, bl, a = r+uint32(p[0]), g+uint32(p[1]), bl+uint32(p[2]), a+uint32(p[3])
					n++
				}
			}
			d := dst.Pix[y*dst.Stride+x*4:]
			d[0], d[1], d[2], d[3] = uint8(r/n), uint8(g/n), uint8(bl/n), uint8(a/n)
		}
	}
	return dst
}

// eval 执行一段 JS 表达式，返回 JSON 化的结果；带 ref 时在该节点所在 frame 执行。
func (s *browserSess) eval(ctx context.Context, script, ref string) Result {
	if strings.TrimSpace(script) == "" {
		return Result{Content: "script is required", IsError: true}
	}
	params := map[string]any{"expression": script, "returnByValue": true, "awaitPromise": true}
	session := ""
	if ref != "" {
		hit, ok := s.refs[ref]
		if !ok {
			return Result{Content: "unknown ref: " + ref, IsError: true}
		}
		session = hit.Session
		if hit.Subframe {
			id, ok := s.frameContext(hit.Session, hit.FrameID)
			if !ok {
				return Result{Content: "frame of " + ref + " is reloading; observe again", IsError: true}
			}
			params["contextId"] = id
		}
	}
	raw, err := s.call(ctx, session, "Runtime.evaluate", params)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	if exc, ok := raw["exceptionDetails"].(map[string]any); ok {
		return Result{Content: jsonResult(map[string]any{"error": exc["text"], "exception": exc["exception"]}), IsError: true}
	}
	value := any(nil)
	if r, ok := raw["result"].(map[string]any); ok {
		value = r["value"]
	}
	return Result{Content: jsonResult(map[string]any{"value": value})}
}

func (s *browserSess) doAct(ctx context.Context, input map[string]any) error {
	action := strings.ToLower(strings.TrimSpace(stringFromAny(input["action"])))
	ref := strings.TrimSpace(stringFromAny(input["ref"]))
	switch action {
	case "click":
		if ref != "" {
			return s.clickRef(ctx, ref)
		}
		if s.shotScale <= 0 {
			return fmt.Errorf("x,y are pixels of the latest screenshot; call BrowserObserve first")
		}
		x, y := floatFromAny(input["x"]), floatFromAny(input["y"])
		return s.clickXY(ctx, x/s.shotScale, y/s.shotScale)
	case "type":
		text := stringFromAny(input["text"])
		if ref != "" {
			if err := s.clickRef(ctx, ref); err != nil {
				return err
			}
		}
		_, err := s.send(ctx, "Input.insertText", map[string]any{"text": text})
		return err
	case "press":
		return s.pressKey(ctx, stringFromAny(input["key"]))
	case "upload":
		return s.uploadFile(ctx, ref, input)
	case "scroll":
		dy := floatFromAny(input["dy"])
		if ref != "" {
			if hit, ok := s.refs[ref]; ok && hit.HasBox {
				_, err := s.send(ctx, "Input.dispatchMouseEvent", map[string]any{
					"type": "mouseWheel", "x": hit.X + hit.W/2, "y": hit.Y + hit.H/2,
					"deltaX": 0, "deltaY": dy,
				})
				return err
			}
		}
		_, err := s.send(ctx, "Runtime.evaluate", map[string]any{
			"expression": fmt.Sprintf("window.scrollBy(0, %v)", dy),
		})
		return err
	default:
		return fmt.Errorf("unsupported action %q", action)
	}
}

// uploadFile 把工作区上的文件路径注入 ref 指向的 <input type=file>。
// files 须为目标工作环境上的绝对路径（用例脚本在其 cwd 下用 resolve 得到）。
func (s *browserSess) uploadFile(ctx context.Context, ref string, input map[string]any) error {
	hit, ok := s.refs[ref]
	if !ok || hit.BackendNodeID == 0 {
		return fmt.Errorf("unknown ref: %s", ref)
	}
	var files []string
	if raw, ok := input["files"].([]any); ok {
		for _, f := range raw {
			if name := strings.TrimSpace(stringFromAny(f)); name != "" {
				files = append(files, name)
			}
		}
	}
	if len(files) == 0 {
		return fmt.Errorf("upload: files is required")
	}
	_, err := s.call(ctx, hit.Session, "DOM.setFileInputFiles", map[string]any{
		"files":         files,
		"backendNodeId": hit.BackendNodeID,
	})
	return err
}

func (s *browserSess) clickRef(ctx context.Context, ref string) error {
	hit, ok := s.refs[ref]
	if !ok || !hit.HasBox {
		return fmt.Errorf("unknown ref: %s", ref)
	}
	return s.clickXY(ctx, hit.X+hit.W/2, hit.Y+hit.H/2)
}

func (s *browserSess) clickXY(ctx context.Context, x, y float64) error {
	if _, err := s.send(ctx, "Input.dispatchMouseEvent", map[string]any{
		"type": "mousePressed", "x": x, "y": y, "button": "left", "clickCount": 1,
	}); err != nil {
		return err
	}
	_, err := s.send(ctx, "Input.dispatchMouseEvent", map[string]any{
		"type": "mouseReleased", "x": x, "y": y, "button": "left", "clickCount": 1,
	})
	return err
}

func (s *browserSess) pressKey(ctx context.Context, key string) error {
	k := strings.TrimSpace(key)
	spec := map[string]string{"key": k, "code": k}
	switch strings.ToLower(k) {
	case "enter", "return":
		spec = map[string]string{"key": "Enter", "code": "Enter", "text": "\r"}
	case "tab":
		spec = map[string]string{"key": "Tab", "code": "Tab"}
	case "escape", "esc":
		spec = map[string]string{"key": "Escape", "code": "Escape"}
	case "backspace":
		spec = map[string]string{"key": "Backspace", "code": "Backspace"}
	default:
		if len([]rune(k)) == 1 {
			spec["text"] = k
			spec["code"] = "Key" + strings.ToUpper(k)
		}
	}
	down := map[string]any{"type": "keyDown", "key": spec["key"], "code": spec["code"]}
	up := map[string]any{"type": "keyUp", "key": spec["key"], "code": spec["code"]}
	if t := spec["text"]; t != "" {
		down["text"] = t
	}
	if _, err := s.send(ctx, "Input.dispatchKeyEvent", down); err != nil {
		return err
	}
	_, err := s.send(ctx, "Input.dispatchKeyEvent", up)
	return err
}
