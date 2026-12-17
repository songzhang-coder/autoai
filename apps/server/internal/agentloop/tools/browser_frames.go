package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"
)

// 页面内 iframe 的 CDP 视图：同进程子 frame 按 frameId 读取；跨进程 iframe 经
// Target.setAutoAttach(flatten) 以子会话接入，坐标加上父会话里 iframe 元素的内容框原点。

// browserTarget 一个已接入的跨进程 iframe 子会话。
type browserTarget struct {
	targetID string
	parent   string
	url      string
	ready    chan struct{}
}

type browserFrameKey struct {
	session string
	frame   string
}

// browserScope 一次观察中的一个 frame 及其换算到顶层视口的方式。
type browserScope struct {
	session    string
	frameID    string
	label      string
	offX, offY float64
	// subframe：会话内的子 frame，命中测试须落在本 frame。
	subframe bool
	// owners：跨进程 iframe 链，各级父会话在该点须命中对应 iframe 元素。
	owners []browserOwner
}

type browserOwner struct {
	session    string
	node       int
	offX, offY float64
}

type browserView struct {
	x, y, w, h float64
}

type browserFrameNode struct {
	Frame struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	} `json:"frame"`
	ChildFrames []browserFrameNode `json:"childFrames"`
}

const browserPrepareTimeout = 10 * time.Second

func (s *browserSess) onEvent(session, method string, params json.RawMessage) {
	switch method {
	case "Target.attachedToTarget":
		var p struct {
			SessionID  string `json:"sessionId"`
			TargetInfo struct {
				TargetID string `json:"targetId"`
				Type     string `json:"type"`
				URL      string `json:"url"`
			} `json:"targetInfo"`
		}
		if json.Unmarshal(params, &p) != nil || p.SessionID == "" {
			return
		}
		if p.TargetInfo.Type != "iframe" {
			go s.detachTarget(p.SessionID)
			return
		}
		t := &browserTarget{targetID: p.TargetInfo.TargetID, parent: session, url: p.TargetInfo.URL, ready: make(chan struct{})}
		s.framesMu.Lock()
		s.targets[p.SessionID] = t
		s.framesMu.Unlock()
		go s.prepareTarget(p.SessionID, t)
	case "Target.detachedFromTarget":
		var p struct {
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		s.framesMu.Lock()
		delete(s.targets, p.SessionID)
		for k := range s.contexts {
			if k.session == p.SessionID {
				delete(s.contexts, k)
			}
		}
		s.framesMu.Unlock()
	case "Runtime.executionContextCreated":
		var p struct {
			Context struct {
				ID      int `json:"id"`
				AuxData struct {
					FrameID   string `json:"frameId"`
					IsDefault bool   `json:"isDefault"`
				} `json:"auxData"`
			} `json:"context"`
		}
		if json.Unmarshal(params, &p) != nil || !p.Context.AuxData.IsDefault || p.Context.AuxData.FrameID == "" {
			return
		}
		s.framesMu.Lock()
		s.contexts[browserFrameKey{session, p.Context.AuxData.FrameID}] = p.Context.ID
		s.framesMu.Unlock()
	case "Runtime.executionContextDestroyed":
		var p struct {
			ID int `json:"executionContextId"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		s.framesMu.Lock()
		for k, id := range s.contexts {
			if k.session == session && id == p.ID {
				delete(s.contexts, k)
			}
		}
		s.framesMu.Unlock()
	case "Runtime.executionContextsCleared":
		s.framesMu.Lock()
		for k := range s.contexts {
			if k.session == session {
				delete(s.contexts, k)
			}
		}
		s.framesMu.Unlock()
	}
}

// prepareTarget 打开子会话所需的 CDP 域，并让其嵌套的跨进程 iframe 也自动接入。
func (s *browserSess) prepareTarget(session string, t *browserTarget) {
	defer close(t.ready)
	ctx, cancel := context.WithTimeout(context.Background(), browserPrepareTimeout)
	defer cancel()
	for _, m := range []string{"Runtime.enable", "DOM.enable", "Accessibility.enable"} {
		if _, err := s.call(ctx, session, m, map[string]any{}); err != nil {
			return
		}
	}
	_, _ = s.call(ctx, session, "Target.setAutoAttach", browserAutoAttach)
}

func (s *browserSess) detachTarget(session string) {
	ctx, cancel := context.WithTimeout(context.Background(), browserPrepareTimeout)
	defer cancel()
	_, _ = s.call(ctx, "", "Target.detachFromTarget", map[string]any{"sessionId": session})
}

var browserAutoAttach = map[string]any{"autoAttach": true, "waitForDebuggerOnStart": false, "flatten": true}

func (s *browserSess) childTargets(parent string) map[string]*browserTarget {
	s.framesMu.Lock()
	defer s.framesMu.Unlock()
	out := map[string]*browserTarget{}
	for sid, t := range s.targets {
		if t.parent == parent {
			out[sid] = t
		}
	}
	return out
}

func (s *browserSess) frameContext(session, frameID string) (int, bool) {
	s.framesMu.Lock()
	defer s.framesMu.Unlock()
	id, ok := s.contexts[browserFrameKey{session, frameID}]
	return id, ok
}

// layout 读取顶层可视视口（CSS 像素，文档坐标原点）。
func (s *browserSess) layout(ctx context.Context) (browserView, error) {
	raw, err := s.send(ctx, "Page.getLayoutMetrics", map[string]any{})
	if err != nil {
		return browserView{}, err
	}
	vp, _ := raw["cssVisualViewport"].(map[string]any)
	v := browserView{
		x: floatFromAny(vp["pageX"]), y: floatFromAny(vp["pageY"]),
		w: floatFromAny(vp["clientWidth"]), h: floatFromAny(vp["clientHeight"]),
	}
	if v.w <= 0 || v.h <= 0 {
		return browserView{}, fmt.Errorf("page viewport size unavailable")
	}
	return v, nil
}

// frameScopes 列出顶层页面与全部 iframe（含跨进程）的观察范围，顶层页面在首位。
func (s *browserSess) frameScopes(ctx context.Context) ([]browserScope, error) {
	return s.collectScopes(ctx, browserScope{})
}

func (s *browserSess) collectScopes(ctx context.Context, root browserScope) ([]browserScope, error) {
	raw, err := s.call(ctx, root.session, "Page.getFrameTree", map[string]any{})
	if err != nil {
		return nil, err
	}
	var tree browserFrameNode
	if err := decodeField(raw, "frameTree", &tree); err != nil {
		return nil, err
	}
	var scopes []browserScope
	var walk func(n browserFrameNode, depth int)
	walk = func(n browserFrameNode, depth int) {
		sc := root
		sc.frameID = n.Frame.ID
		if depth > 0 {
			sc.subframe = true
			sc.label = s.frameLabel(ctx, root.session, n.Frame.ID, n.Frame.URL)
		}
		scopes = append(scopes, sc)
		for _, c := range n.ChildFrames {
			walk(c, depth+1)
		}
	}
	walk(tree, 0)
	for sid, t := range s.childTargets(root.session) {
		child, ok := s.childScope(ctx, root, sid, t)
		if !ok {
			continue
		}
		sub, err := s.collectScopes(ctx, child)
		if err != nil {
			continue
		}
		scopes = append(scopes, sub...)
	}
	return scopes, nil
}

// childScope 定位跨进程 iframe 在父会话中的元素；iframe 正在卸载或尚未布局时返回 false。
func (s *browserSess) childScope(ctx context.Context, parent browserScope, session string, t *browserTarget) (browserScope, bool) {
	select {
	case <-t.ready:
	case <-ctx.Done():
		return browserScope{}, false
	}
	owner, err := s.call(ctx, parent.session, "DOM.getFrameOwner", map[string]any{"frameId": t.targetID})
	if err != nil {
		return browserScope{}, false
	}
	node := int(floatFromAny(owner["backendNodeId"]))
	box, ok := s.nodeBox(ctx, parent.session, node)
	if !ok {
		return browserScope{}, false
	}
	label := s.nodeTitle(ctx, parent.session, node)
	if label == "" {
		label = t.url
	}
	owners := append(append([]browserOwner(nil), parent.owners...), browserOwner{
		session: parent.session, node: node, offX: parent.offX, offY: parent.offY,
	})
	return browserScope{
		session: session,
		label:   label,
		offX:    parent.offX + box.X,
		offY:    parent.offY + box.Y,
		owners:  owners,
	}, true
}

// frameLabel 取同进程子 frame 的 iframe 元素 title，缺省用 frame URL。
func (s *browserSess) frameLabel(ctx context.Context, session, frameID, url string) string {
	owner, err := s.call(ctx, session, "DOM.getFrameOwner", map[string]any{"frameId": frameID})
	if err == nil {
		if title := s.nodeTitle(ctx, session, int(floatFromAny(owner["backendNodeId"]))); title != "" {
			return title
		}
	}
	return url
}

func (s *browserSess) nodeTitle(ctx context.Context, session string, node int) string {
	raw, err := s.call(ctx, session, "DOM.describeNode", map[string]any{"backendNodeId": node})
	if err != nil {
		return ""
	}
	n, _ := raw["node"].(map[string]any)
	attrs, _ := n["attributes"].([]any)
	for i := 0; i+1 < len(attrs); i += 2 {
		if stringFromAny(attrs[i]) == "title" {
			return stringFromAny(attrs[i+1])
		}
	}
	return ""
}

// nodeBox 取节点内容框在其会话视口中的外接矩形。
func (s *browserSess) nodeBox(ctx context.Context, session string, node int) (browserRef, bool) {
	box, err := s.call(ctx, session, "DOM.getBoxModel", map[string]any{"backendNodeId": node})
	if err != nil {
		return browserRef{}, false
	}
	model, _ := box["model"].(map[string]any)
	content, _ := model["content"].([]any)
	if len(content) < 8 {
		return browserRef{}, false
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for i := 0; i < 8; i += 2 {
		x, y := floatFromAny(content[i]), floatFromAny(content[i+1])
		minX, maxX = math.Min(minX, x), math.Max(maxX, x)
		minY, maxY = math.Min(minY, y), math.Max(maxY, y)
	}
	return browserRef{X: minX, Y: minY, W: maxX - minX, H: maxY - minY, HasBox: true}, true
}

// visible 判断顶层视口坐标 (gx,gy) 处最上层显示的正是该 frame 的内容。
func (s *browserSess) visible(ctx context.Context, sc browserScope, view browserView, gx, gy float64) bool {
	if gx < 0 || gy < 0 || gx >= view.w || gy >= view.h {
		return false
	}
	if sc.subframe {
		hit, err := s.hitTest(ctx, sc.session, gx-sc.offX, gy-sc.offY)
		if err != nil || stringFromAny(hit["frameId"]) != sc.frameID {
			return false
		}
	}
	for _, o := range sc.owners {
		hit, err := s.hitTest(ctx, o.session, gx-o.offX, gy-o.offY)
		if err != nil || int(floatFromAny(hit["backendNodeId"])) != o.node {
			return false
		}
	}
	return true
}

func (s *browserSess) hitTest(ctx context.Context, session string, x, y float64) (map[string]any, error) {
	return s.call(ctx, session, "DOM.getNodeForLocation", map[string]any{
		"x": int(math.Round(x)), "y": int(math.Round(y)), "includeUserAgentShadowDOM": false,
	})
}

func decodeField(raw map[string]any, key string, v any) error {
	b, err := json.Marshal(raw[key])
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
