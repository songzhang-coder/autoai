package gateway

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"autoai/agent/internal/access"
	"autoai/agent/internal/auth"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/httpx"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/common/wsx"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/linuxhost"
	sessionsvc "autoai/agent/internal/session"

	"github.com/gorilla/websocket"
)

// Server 承载 HTTP、REST、静态资源和浏览器 WebSocket 网关。
type Server struct {
	ctx      *app.AppContext
	kernel   *kernel.Kernel
	modules  []app.AppModule
	mux      *http.ServeMux
	upgrader websocket.Upgrader
	// static 是前端静态资源源，目录由 WS_STATIC_DIR 指定（外置，不进二进制）。
	static      fs.FS
	staticLabel string
	// pluginUI 插件源（WS_PLUGIN_ORIGIN）的唯一处理器；pluginHost 为该源的 Host，按请求 Host 分流。
	pluginUI   http.Handler
	pluginHost string
	// deviceByConn：控制面连接 → deviceId；connByDevice：deviceId → 当前持有连接（防旧连接断开误删）。
	deviceMu     sync.Mutex
	deviceByConn map[string]string
	connByDevice map[string]string
}

// NewServer 创建 Go 版 Agent 网关。
func NewServer(ctx *app.AppContext, modules []app.AppModule, k *kernel.Kernel) *Server {
	return &Server{
		ctx:          ctx,
		kernel:       k,
		modules:      modules,
		mux:          http.NewServeMux(),
		deviceByConn: map[string]string{},
		connByDevice: map[string]string{},
		upgrader: websocket.Upgrader{
			CheckOrigin: access.SameOrigin,
		},
	}
}

// openStaticDir 打开外置前端目录；目录与 index.html 必须存在。
func openStaticDir(dir string) (fs.FS, error) {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return nil, fmt.Errorf("WS_STATIC_DIR 未配置：前端静态目录必须外置")
	}
	info, err := os.Stat(trimmed)
	if err != nil {
		return nil, fmt.Errorf("WS_STATIC_DIR=%s：%w", trimmed, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("WS_STATIC_DIR=%s 不是目录", trimmed)
	}
	if _, err := os.Stat(filepath.Join(trimmed, "index.html")); err != nil {
		return nil, fmt.Errorf("WS_STATIC_DIR=%s 缺少 index.html：%w", trimmed, err)
	}
	return os.DirFS(trimmed), nil
}

// Init 初始化模块、注册公共路由和领域路由。
func (s *Server) Init() error {
	staticFS, err := openStaticDir(s.ctx.Config.StaticDir)
	if err != nil {
		return err
	}
	s.static = staticFS
	s.staticLabel = strings.TrimSpace(s.ctx.Config.StaticDir)
	access.HandlePublic(s.mux, "/healthz", s.handleHealthz)
	access.Handle(s.ctx, s.mux, "/ws", access.Kinds(access.Web, access.Runner), s.handleChannelWS)
	access.Handle(s.ctx, s.mux, "/ws/voice", access.Kinds(access.Web, access.Runner), s.handleVoiceWS)
	access.HandlePublic(s.mux, "/ws/device", s.handleDeviceWS)
	access.HandlePublic(s.mux, "/ws/device/rc", s.handleDeviceRCWS)
	access.HandlePublic(s.mux, "/ws/device/live", s.handleDeviceLiveWS)
	access.HandlePublic(s.mux, "/ws/device/audio", s.handleDeviceAudioWS)
	for _, module := range s.modules {
		if err := module.Init(s.ctx); err != nil {
			return fmt.Errorf("init module %s: %w", module.Name(), err)
		}
		if err := module.RegisterRoutes(s.mux); err != nil {
			return fmt.Errorf("register module %s: %w", module.Name(), err)
		}
	}
	access.HandlePublic(s.mux, "/", s.handleRoot)
	return s.initPluginOrigin()
}

type pluginUIProvider interface {
	PluginUIHandler() (http.Handler, error)
}

// initPluginOrigin 配置了插件源时挂上插件页面处理器；插件源不能与主站同 Host。
func (s *Server) initPluginOrigin() error {
	raw := s.ctx.Config.PluginOrigin
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || (u.Path != "" && u.Path != "/") {
		return fmt.Errorf("WS_PLUGIN_ORIGIN=%s 必须是 scheme://host[:port]", raw)
	}
	if pub, err := url.Parse(auth.PublicOrigin(nil)); err == nil && strings.EqualFold(pub.Host, u.Host) {
		return fmt.Errorf("WS_PLUGIN_ORIGIN=%s 不能与主站同源", raw)
	}
	for _, module := range s.modules {
		if p, ok := module.(pluginUIProvider); ok {
			h, err := p.PluginUIHandler()
			if err != nil {
				return err
			}
			s.pluginUI = h
			s.pluginHost = strings.ToLower(u.Host)
			return nil
		}
	}
	return errors.New("WS_PLUGIN_ORIGIN 已配置但没有模块提供插件页面")
}

// Start 启动所有模块并监听端口；配置了 TLS 时由网关自己终止 HTTPS（单镜像直接对外提供 443）。
//
// 服务以 root 运行，443 由这里直接绑定——不需要 setcap / 文件能力 / 反向代理。
// TLS 开启时另在 127.0.0.1 与 desk 网络网关 IP 的 WS_LOOPBACK_PORT 起明文 HTTP，供 Cursor Host MCP / 插件脚本按会话回调。
func (s *Server) Start(ctx context.Context) error {
	for _, module := range s.modules {
		if err := module.Start(ctx); err != nil {
			return fmt.Errorf("start module %s: %w", module.Name(), err)
		}
	}
	addr := s.ctx.Config.Addr()
	tlsCfg := s.ctx.Config.TLS
	if !tlsCfg.Enabled {
		s.listenPluginPort(func(a string) error { return http.ListenAndServe(a, s) })
		s.ctx.Logger.Info("agent go gateway started", "addr", addr, "scheme", "http", "static", s.staticLabel)
		return http.ListenAndServe(addr, s)
	}
	certFile, keyFile, err := tlsCfg.CertFiles()
	if err != nil {
		return fmt.Errorf("prepare tls cert: %w", err)
	}
	s.listenPluginPort(func(a string) error { return http.ListenAndServeTLS(a, certFile, keyFile, s) })
	loopback := s.ctx.Config.LoopbackHTTPOrigin()
	guestOrigin := s.ctx.Config.GuestHTTPOrigin()
	loopPort := strconv.Itoa(s.ctx.Config.LoopbackPort)
	if s.ctx.Config.LoopbackPort <= 0 {
		loopPort = "8765"
	}
	// desk 网络仍保证内置 Linux 容器可达宿主机；明文口按 AUTOAI_HTTP_ORIGIN 对齐监听。
	if _, err := linuxhost.EnsureDeskNetwork(ctx); err != nil {
		return fmt.Errorf("prepare linux host network: %w", err)
	}
	for _, loopAddr := range plaintextHTTPBindAddrs(loopPort, s.ctx.Config.GuestHTTPOriginHost()) {
		go func(loopAddr string) {
			s.ctx.Logger.Info("agent go plaintext http", "addr", loopAddr, "loopback", loopback, "guestOrigin", guestOrigin)
			if err := http.ListenAndServe(loopAddr, s); err != nil {
				s.ctx.Logger.Error("plaintext http failed", "addr", loopAddr, "err", err)
			}
		}(loopAddr)
	}
	s.ctx.Logger.Info("agent go gateway started", "addr", addr, "scheme", "https", "cert", certFile, "static", s.staticLabel, "loopback", loopback, "guestOrigin", guestOrigin)
	return http.ListenAndServeTLS(addr, certFile, keyFile, s)
}

// plaintextHTTPBindAddrs TLS 旁路明文口监听地址。
// 配置为回环时只听 127.0.0.1；否则听 0.0.0.0，使 AUTOAI_HTTP_ORIGIN 上写的可达 IP 都能进。
func plaintextHTTPBindAddrs(loopPort, guestHost string) []string {
	guestHost = strings.TrimSpace(guestHost)
	switch strings.ToLower(guestHost) {
	case "", "127.0.0.1", "localhost", "::1":
		return []string{net.JoinHostPort("127.0.0.1", loopPort)}
	default:
		return []string{net.JoinHostPort("0.0.0.0", loopPort)}
	}
}

// listenPluginPort 无反向代理时插件源靠独立端口区分 Host；同一处理器按 Host 分流。
func (s *Server) listenPluginPort(serve func(addr string) error) {
	port := s.ctx.Config.PluginPort
	if port <= 0 {
		return
	}
	addr := net.JoinHostPort(s.ctx.Config.ListenHost, strconv.Itoa(port))
	go func() {
		s.ctx.Logger.Info("plugin origin listener", "addr", addr, "origin", s.ctx.Config.PluginOrigin)
		if err := serve(addr); err != nil {
			s.ctx.Logger.Error("plugin origin listener failed", "addr", addr, "err", err)
		}
	}()
}

// Stop 按注册顺序逆序停止模块。
func (s *Server) Stop(ctx context.Context) error {
	var result error
	for i := len(s.modules) - 1; i >= 0; i-- {
		if err := s.modules[i].Stop(ctx); err != nil {
			result = errors.Join(result, err)
		}
	}
	return result
}

// ServeHTTP 处理静态资源优先级，然后交给路由表。
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.pluginUI != nil && strings.EqualFold(r.Host, s.pluginHost) {
		s.pluginUI.ServeHTTP(w, r)
		return
	}
	if (strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/ws" || strings.HasPrefix(r.URL.Path, "/ws/")) && !access.SameOrigin(r) {
		httpx.Error(w, http.StatusForbidden, errors.New("cross-origin request rejected"))
		return
	}
	if s.tryStatic(w, r) {
		return
	}
	if gzipEnabledForAPI(r) {
		gz := gzip.NewWriter(w)
		defer gz.Close()
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		s.mux.ServeHTTP(gzipResponseWriter{ResponseWriter: w, Writer: gz}, r)
		return
	}
	s.mux.ServeHTTP(w, r)
}

type gzipResponseWriter struct {
	http.ResponseWriter
	io.Writer
}

// Write 将 API 响应体写入 gzip 流，减少历史回放这类大 JSON 在浏览器链路上的传输耗时。
func (w gzipResponseWriter) Write(body []byte) (int, error) {
	return w.Writer.Write(body)
}

// Flush 将 gzip 缓冲刷到客户端，供流式 API 在启用 gzip 时仍能实时推送。
func (w gzipResponseWriter) Flush() {
	if gz, ok := w.Writer.(*gzip.Writer); ok {
		_ = gz.Flush()
	}
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func gzipEnabledForAPI(r *http.Request) bool {
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		return false
	}
	if strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade") {
		return false
	}
	return strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
}

// handleHealthz 返回服务和模块健康状态。
func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet) {
		return
	}
	modules := make([]app.ModuleHealth, 0, len(s.modules))
	for _, module := range s.modules {
		modules = append(modules, module.Health(r.Context()))
	}
	httpx.Success(w, map[string]any{"modules": modules})
}

// handleChannelWS 会话通道：Cookie（web）与 Runner（插件 listen）同一条口，登记后按 listen 收全量信封。
func (s *Server) handleChannelWS(w http.ResponseWriter, r *http.Request) {
	p, ok := access.Require(s.ctx, w, r, access.Web, access.Runner)
	if !ok {
		return
	}
	if p.Kind == access.Web {
		if err := auth.RequireMatchingQueryUserID(r, p.UserID); err != nil {
			httpx.Error(w, http.StatusForbidden, err)
			return
		}
	}
	channel := strings.TrimSpace(r.URL.Query().Get("channel"))
	if channel == "" {
		if p.Kind == access.Web {
			channel = app.ChannelWeb
		} else {
			httpx.Error(w, http.StatusBadRequest, errors.New("channel is required"))
			return
		}
	}
	listenAll := strings.TrimSpace(r.URL.Query().Get("listen")) == app.ChannelListenAll
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	var writeMu sync.Mutex
	writeJSON := func(value any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return wsx.WriteJSON(conn, value)
	}
	stopPing := wsKeepalive(conn, &writeMu)
	defer stopPing()
	connID, err := s.ctx.Runtime.RegisterChannelConnection(r.Context(), app.ChannelConnectionRequest{
		UserID:    p.UserID,
		Channel:   channel,
		ListenAll: listenAll,
		Push:      func(envelope wsx.Envelope) error { return writeJSON(envelope) },
	})
	if err != nil {
		_ = writeJSON(map[string]any{"error": true, "message": err.Error()})
		return
	}
	defer func() {
		_ = s.ctx.Runtime.UnregisterChannelConnection(context.Background(), connID)
	}()

	terminalID := ""
	if dm := s.desktopManager(); dm != nil {
		if rec, err := dm.EnsurePlatformLinuxDevice(p.UserID); err == nil {
			terminalID = rec.DeviceID
		}
	}
	readyData := map[string]any{
		"userId":       p.UserID,
		"connectionId": connID,
		"channel":      channel,
	}
	if s.kernel != nil && terminalID != "" {
		focusBot := ""
		if sid := strings.TrimSpace(r.URL.Query().Get("sessionId")); sid != "" && s.ctx.Store != nil {
			focusBot, _ = s.ctx.Store.SessionBotID(r.Context(), p.UserID, sid)
		}
		if bundle, err := s.kernel.Resolve(r.Context(), p.UserID, focusBot, terminalID); err == nil {
			readyData["contributions"] = kernel.HostContributions(bundle)
		}
	}
	if p.Kind == access.Web {
		readyData["user"] = s.channelReadyUser(r, p.UserID)
	}
	_ = writeJSON(wsx.NewSnapshot("", p.UserID, "channel.ready", readyData))

	focusSessionID := strings.TrimSpace(r.URL.Query().Get("sessionId"))
	if focusSessionID != "" {
		if _, err := s.focusChannelSession(r.Context(), p, focusSessionID, connID, writeJSON); err != nil {
			_ = writeJSON(map[string]any{"error": true, "message": err.Error()})
			return
		}
	}

	pluginActionSlots := make(chan struct{}, pluginActionSlotsPerConn)
	for {
		_, payload, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if handled, _ := s.handlePluginActionWS(r.Context(), payload, p, pluginActionSlots, writeJSON); handled {
			continue
		}
		if listened, _ := s.handleListenSession(r.Context(), payload, p, connID, writeJSON); listened {
			continue
		}
		if s.handleUnlistenSession(payload, connID) {
			continue
		}
		if switched, _ := s.handleSwitchSession(r.Context(), payload, p, connID, writeJSON); switched {
			continue
		}
		targetSessionID, err := sessionIDFromWSPayload(payload)
		if err == nil {
			err = s.authorizeSession(r.Context(), p, targetSessionID)
		}
		if err != nil {
			_ = writeJSON(map[string]any{"error": true, "message": err.Error()})
			continue
		}
		payloadCopy := append([]byte(nil), payload...)
		s.ctx.Runtime.ListenChannelSession(targetSessionID, connID)
		go func() {
			if err := s.ctx.Runtime.HandleSessionMessage(r.Context(), targetSessionID, channel, payloadCopy); err != nil {
				_ = writeJSON(map[string]any{"error": true, "message": err.Error()})
			}
		}()
	}
}

// handleDeviceWS 执行目标控制面：登记、心跳、runtime.* 中继。
// 对端为 autoai-runtime：用户设备令牌（Authorization: Bearer；平台内置或自建）。
func (s *Server) handleDeviceWS(w http.ResponseWriter, r *http.Request) {
	user, runtimeDevice, kindHint, token, status, err := s.resolveDevicePeer(r)
	if err != nil {
		httpx.Error(w, status, err)
		return
	}
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	connID := fmt.Sprintf("device-%p", conn)
	defer s.unbindDeviceConn(connID)

	var writeMu sync.Mutex
	var closeOnce sync.Once
	writeJSON := func(value any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(wsPingWriteWait))
		err := wsx.WriteJSON(conn, value)
		_ = conn.SetWriteDeadline(time.Time{})
		if err != nil {
			closeOnce.Do(func() { _ = conn.Close() })
		}
		return err
	}
	kick := func() {
		closeOnce.Do(func() { _ = conn.Close() })
	}
	stopPing := wsKeepalive(conn, &writeMu)
	defer stopPing()
	_ = writeJSON(map[string]any{"type": "device.ready", "userId": user})

	boundDevice := runtimeDevice
	for {
		_, payload, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if !s.handleDeviceRuntimeWS(payload, user, &boundDevice, kindHint, token, connID, writeJSON, kick) {
			_ = writeJSON(map[string]any{"type": "device.error", "message": "unsupported message"})
		}
	}
}

// handleDeviceRCWS 设备按 runtime.rc.open 下发的 sid 拨入远控数据通道；鉴权与 /ws/device 相同。
func (s *Server) handleDeviceRCWS(w http.ResponseWriter, r *http.Request) {
	user, runtimeDevice, _, _, status, err := s.resolveDevicePeer(r)
	if err != nil {
		httpx.Error(w, status, err)
		return
	}
	mgr := s.desktopManager()
	if mgr == nil || mgr.Devices() == nil {
		httpx.Error(w, http.StatusInternalServerError, fmt.Errorf("device registry unavailable"))
		return
	}
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	if err := mgr.Devices().AttachRC(conn, user, runtimeDevice, r.URL.Query().Get("sid")); err != nil {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, err.Error()), time.Now().Add(time.Second))
	}
}

// handleDeviceLiveWS 设备按 runtime.live.open 拨入模型画面通道。
func (s *Server) handleDeviceLiveWS(w http.ResponseWriter, r *http.Request) {
	user, runtimeDevice, _, _, status, err := s.resolveDevicePeer(r)
	if err != nil {
		httpx.Error(w, status, err)
		return
	}
	mgr := s.desktopManager()
	if mgr == nil || mgr.Devices() == nil {
		httpx.Error(w, http.StatusInternalServerError, fmt.Errorf("device registry unavailable"))
		return
	}
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	if err := mgr.Devices().AttachLive(conn, user, runtimeDevice, r.URL.Query().Get("sid")); err != nil {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, err.Error()), time.Now().Add(time.Second))
	}
}

// handleDeviceAudioWS 设备按 runtime.audio.open 拨入本机声卡通道，再挂入 /ws/voice Hub。
func (s *Server) handleDeviceAudioWS(w http.ResponseWriter, r *http.Request) {
	user, runtimeDevice, _, _, status, err := s.resolveDevicePeer(r)
	if err != nil {
		httpx.Error(w, status, err)
		return
	}
	mgr := s.desktopManager()
	if mgr == nil || mgr.Devices() == nil {
		httpx.Error(w, http.StatusInternalServerError, fmt.Errorf("device registry unavailable"))
		return
	}
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	if err := mgr.Devices().AttachAudio(conn, user, runtimeDevice, r.URL.Query().Get("sid")); err != nil {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, err.Error()), time.Now().Add(time.Second))
	}
}

// resolveDevicePeer 鉴别 /ws/device 对端：仅接受 Bearer 用户设备令牌。
func (s *Server) resolveDevicePeer(r *http.Request) (user, runtimeDevice, kindHint, token string, status int, err error) {
	tok, ok := strings.CutPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
	if !ok {
		return "", "", "", "", http.StatusUnauthorized, fmt.Errorf("runtime token required")
	}
	token = strings.TrimSpace(tok)
	user = strings.TrimSpace(r.URL.Query().Get("userId"))
	deviceID, kind, ok := desktop.ResolveRuntimeBearer(s.desktopManager(), user, token)
	if !ok {
		return "", "", "", "", http.StatusUnauthorized, fmt.Errorf("invalid runtime token")
	}
	return user, deviceID, kind, token, 0, nil
}

// focusChannelSession 附着会话上下文，并把该连接接到这个 session 上。
func (s *Server) focusChannelSession(ctx context.Context, p access.Principal, sessionID, connID string, writeJSON func(any) error) (app.SessionAttachResult, error) {
	if strings.TrimSpace(sessionID) != "" && strings.TrimSpace(connID) != "" {
		s.ctx.Runtime.FocusChannelSession(sessionID, connID)
	}
	result, err := s.ctx.Runtime.AttachSession(ctx, app.SessionAttachRequest{
		UserID:    p.UserID,
		SessionID: sessionID,
		Mode:      app.SessionAttachBrowser,
	})
	if err != nil {
		return app.SessionAttachResult{}, err
	}
	meta, err := s.sessionMetaPayload(ctx, result.SessionID, result.UserID, map[string]any{
		"sessionId": result.SessionID,
		"userId":    result.UserID,
	})
	if err != nil {
		return app.SessionAttachResult{}, err
	}
	_ = writeJSON(wsx.NewSnapshot(result.SessionID, result.UserID, "session.snapshot", meta))
	_ = writeJSON(wsx.NewSnapshot(result.SessionID, result.UserID, "session.ready", map[string]any{
		"sessionId": result.SessionID,
		"userId":    result.UserID,
	}))
	if result.SessionID != "" && strings.TrimSpace(connID) != "" && result.SessionID != strings.TrimSpace(sessionID) {
		s.ctx.Runtime.FocusChannelSession(result.SessionID, connID)
	}
	return result, nil
}

func (s *Server) handleSwitchSession(ctx context.Context, payload []byte, p access.Principal, connID string, writeJSON func(any) error) (bool, string) {
	var msg map[string]any
	if err := json.Unmarshal(payload, &msg); err != nil {
		return false, ""
	}
	if stringFromWSValue(msg["type"], "") != "switchSession" {
		return false, ""
	}
	sessionID := strings.TrimSpace(stringFromWSValue(msg["sessionId"], ""))
	userID := strings.TrimSpace(stringFromWSValue(msg["userId"], ""))
	if userID == "" {
		userID = p.UserID
	}
	if userID != p.UserID {
		_ = writeJSON(map[string]any{"error": true, "message": "userId 与当前登录用户不一致"})
		return true, ""
	}
	if sessionID == "" {
		// 空 sessionId 的 switchSession = 切到「新建草稿」：只回一个空草稿快照，
		// 不落库、不建会话。会话只能由 POST /api/sessions 显式创建，
		// 避免「本来没有会话」被顺手建出一条调用方并不知情的会话。
		draft := map[string]any{
			"sessionId": "",
			"userId":    userID,
			"draft":     true,
		}
		_ = writeJSON(wsx.NewSnapshot("", userID, "session.snapshot", draft))
		_ = writeJSON(wsx.NewSnapshot("", userID, "session.ready", draft))
		return true, ""
	}
	result, err := s.focusChannelSession(ctx, p, sessionID, connID, writeJSON)
	if err != nil {
		_ = writeJSON(map[string]any{"error": true, "message": err.Error()})
		return true, ""
	}
	return true, result.SessionID
}

// listenChannelSession 附着会话并把该 session 加入投递集合，不踢掉已订阅的其它会话。
func (s *Server) listenChannelSession(ctx context.Context, p access.Principal, sessionID, connID string, writeJSON func(any) error) (app.SessionAttachResult, error) {
	if strings.TrimSpace(sessionID) != "" && strings.TrimSpace(connID) != "" {
		s.ctx.Runtime.ListenChannelSession(sessionID, connID)
	}
	result, err := s.ctx.Runtime.AttachSession(ctx, app.SessionAttachRequest{
		UserID:    p.UserID,
		SessionID: sessionID,
		Mode:      app.SessionAttachBrowser,
	})
	if err != nil {
		return app.SessionAttachResult{}, err
	}
	meta, err := s.sessionMetaPayload(ctx, result.SessionID, result.UserID, map[string]any{
		"sessionId": result.SessionID,
		"userId":    result.UserID,
	})
	if err != nil {
		return app.SessionAttachResult{}, err
	}
	_ = writeJSON(wsx.NewSnapshot(result.SessionID, result.UserID, "session.snapshot", meta))
	_ = writeJSON(wsx.NewSnapshot(result.SessionID, result.UserID, "session.ready", map[string]any{
		"sessionId": result.SessionID,
		"userId":    result.UserID,
	}))
	if result.SessionID != "" && strings.TrimSpace(connID) != "" {
		s.ctx.Runtime.ListenChannelSession(result.SessionID, connID)
	}
	return result, nil
}

func (s *Server) handleListenSession(ctx context.Context, payload []byte, p access.Principal, connID string, writeJSON func(any) error) (bool, string) {
	var msg map[string]any
	if err := json.Unmarshal(payload, &msg); err != nil {
		return false, ""
	}
	if stringFromWSValue(msg["type"], "") != "listen" {
		return false, ""
	}
	sessionID := strings.TrimSpace(stringFromWSValue(msg["sessionId"], ""))
	if sessionID == "" {
		return true, ""
	}
	if sessionID == app.ChannelListenAll {
		s.ctx.Runtime.ListenChannelSession(app.ChannelListenAll, connID)
		return true, ""
	}
	userID := strings.TrimSpace(stringFromWSValue(msg["userId"], ""))
	if userID == "" {
		userID = p.UserID
	}
	if userID != p.UserID {
		_ = writeJSON(map[string]any{"error": true, "message": "userId 与当前登录用户不一致"})
		return true, ""
	}
	result, err := s.listenChannelSession(ctx, p, sessionID, connID, writeJSON)
	if err != nil {
		_ = writeJSON(map[string]any{"error": true, "message": err.Error()})
		return true, ""
	}
	return true, result.SessionID
}

func (s *Server) handleUnlistenSession(payload []byte, connID string) bool {
	var msg map[string]any
	if err := json.Unmarshal(payload, &msg); err != nil {
		return false
	}
	if stringFromWSValue(msg["type"], "") != "unlisten" {
		return false
	}
	sessionID := strings.TrimSpace(stringFromWSValue(msg["sessionId"], ""))
	if sessionID != "" && strings.TrimSpace(connID) != "" {
		s.ctx.Runtime.UnlistenChannelSession(sessionID, connID)
	}
	return true
}

// authorizeSession 通道上行消息指定的会话须属于当前调用方。
func (s *Server) authorizeSession(ctx context.Context, p access.Principal, sessionID string) error {
	_, err := access.Session(ctx, s.ctx.Store, p, sessionID)
	return err
}

// sessionIDFromWSPayload 从浏览器上行消息读取目标 sessionId（必填）。
func sessionIDFromWSPayload(payload []byte) (string, error) {
	var msg map[string]any
	if err := json.Unmarshal(payload, &msg); err != nil {
		return "", errors.New("invalid json payload")
	}
	sessionID := strings.TrimSpace(stringFromWSValue(msg["sessionId"], ""))
	if sessionID == "" {
		return "", errors.New("sessionId is required")
	}
	return sessionID, nil
}

// channelReadyUser 从 Cookie 会话拼出与 /api/auth/me 同形的 user 对象。
func (s *Server) channelReadyUser(r *http.Request, userID string) map[string]any {
	fallback := map[string]any{
		"id":   userID,
		"user": userID,
		"name": userID,
	}
	if r == nil || s.ctx == nil || s.ctx.Store == nil {
		return fallback
	}
	cookie, err := r.Cookie("ws_auth")
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return fallback
	}
	uid, provider, ok := auth.ResolveWebSessionMeta(strings.TrimSpace(cookie.Value))
	if !ok {
		return fallback
	}
	normalized, normErr := app.NormalizeWorkspaceUserID(uid)
	if normErr != nil {
		return fallback
	}
	profile, _ := auth.GetUser(r.Context(), s.ctx.Store, normalized)
	return auth.UserAPIMap(normalized, provider, profile)
}

// sessionMetaPayload 组装附着首包：env、compact 历史首屏、sessionUsage、当前 turn 运行态。
// 运行态在历史之后读取：期间到达的实时事件已投递到连接，前端在首包之后按序应用。
func (s *Server) sessionMetaPayload(ctx context.Context, sessionID, userID string, base map[string]any) (map[string]any, error) {
	meta := base
	if meta == nil {
		meta = map[string]any{}
	}
	if strings.TrimSpace(sessionID) == "" {
		return meta, nil
	}
	sessionID = strings.TrimSpace(sessionID)
	userID = strings.TrimSpace(userID)

	env, err := s.ctx.Store.GetSessionOverrideEnv(ctx, userID, sessionID)
	if err != nil {
		return nil, fmt.Errorf("load session env: %w", err)
	}

	history := store.NewSessionHistory(s.ctx.Store)
	_, botMainErr := s.ctx.Store.GetBotBySession(ctx, userID, sessionID)
	botMain := botMainErr == nil
	var (
		view    map[string]string
		page    store.SessionEventsPage
		usage   map[string]any
		envErr  error
		pageErr error
	)
	var wg sync.WaitGroup
	// 助手本尊 IM 气泡历史走 HTTP rail 一页；附着只带 env / 回合态，直播由 WS 增量叠进同一列表。
	parallel := 2
	if !botMain {
		parallel = 3
	}
	wg.Add(parallel)
	go func() {
		defer wg.Done()
		bundle, err := s.kernel.ResolveSession(ctx, userID, sessionID, env)
		if err != nil {
			envErr = err
			return
		}
		view, envErr = s.kernel.SessionEnv(ctx, bundle, env)
	}()
	if !botMain {
		go func() {
			defer wg.Done()
			page, pageErr = history.LoadCompactedReplayPage(ctx, userID, sessionID, store.CompactedReplayPageOptions{
				Limit: 50,
			})
		}()
	}
	go func() {
		defer wg.Done()
		got, usageErr := sessionsvc.ResolveSessionUsage(ctx, history, userID, sessionID)
		if usageErr == nil {
			usage = got
		}
	}()
	wg.Wait()
	if envErr != nil {
		return nil, envErr
	}
	if pageErr != nil {
		return nil, fmt.Errorf("load session history: %w", pageErr)
	}
	meta["env"] = view
	if botMain {
		// 本尊 IM 另走 HTTP；执行页签靠 ensureReplayHistory 再拉 units。
		meta["messages"] = []map[string]any{}
		meta["messageCount"] = 0
		meta["hasMore"] = false
		meta["nextBefore"] = ""
	} else {
		// 长任务与执行页签同形：附着首包下发已聚合 units，前端只渲染。
		units := page.Units
		if units == nil {
			units = []map[string]any{}
		}
		meta["units"] = units
		meta["messages"] = []map[string]any{}
		meta["messageCount"] = page.MessageCount
		meta["hasMore"] = page.HasMore
		meta["nextBefore"] = page.NextBefore
	}
	if cu, cuErr := s.ctx.Store.GetSessionContextUsage(ctx, sessionID); cuErr == nil && cu != nil {
		meta["contextUsage"] = cu
	} else if !botMain && page.ContextUsage != nil {
		meta["contextUsage"] = page.ContextUsage
	}
	if usage != nil {
		meta["sessionUsage"] = usage
	}
	// Cursor Review 口径：附着首包带上本会话文件编辑工具改过的路径。
	operated := []string{}
	if paths, err := s.ctx.Store.GetSessionCodeChangePaths(ctx, userID, sessionID); err == nil && paths != nil {
		operated = paths
	}
	meta["operatedFiles"] = operated

	running, phase, toolName, _, startedAt := s.ctx.Runtime.SessionTurnRuntimeSnapshot(sessionID)
	meta["running"] = running
	if running {
		meta["phase"] = phase
		if toolName != "" {
			meta["toolName"] = toolName
		}
		if !startedAt.IsZero() {
			meta["startedAt"] = startedAt.UTC().Format(time.RFC3339Nano)
		}
	}
	return meta, nil
}

func stringFromWSValue(value any, fallback string) string {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	return fallback
}

// handleRoot 优先返回 SPA index.html；缺失时输出诊断说明。
func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if s.serveSpaIndex(w, r) {
		return
	}
	w.Header().Set("content-type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("WebSocket: /ws  ·  Device: /ws/device  ·  Runtime PTY: /ws/runtime/pty  ·  API: /api/*\n"))
}

// skipStaticForPath 让 WebSocket 与 API 走 mux，避免 dist 里同名文件抢走握手。
func skipStaticForPath(pathname string) bool {
	return pathname == "/ws" || strings.HasPrefix(pathname, "/ws/") || pathname == "/api" || strings.HasPrefix(pathname, "/api/")
}

// tryStatic 按优先级返回前端静态资源；SPA 路由在无实体文件时回退 index.html。
func (s *Server) tryStatic(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if skipStaticForPath(r.URL.Path) {
		return false
	}
	// 桌面安装包从 WS_DOWNLOAD_DIR 下发。
	if strings.HasPrefix(r.URL.Path, "/downloads/") && s.serveDownload(w, r) {
		return true
	}
	if r.URL.Path == "/" {
		return s.trySpaFallback(w, r)
	}
	name, ok := staticRelPath(r.URL.Path)
	if !ok {
		return false
	}
	return s.serveStaticFile(w, r, name) || s.trySpaFallback(w, r)
}

// trySpaFallback 对 SPA 路由返回 index.html，支持 History API。
// 显式前端路由（如 /settings/models）始终回退；其余仅接受无扩展名且 Accept 含 text/html 的路径，
// 避免把缺失的静态资源 / API 路径误判成 200。
func (s *Server) trySpaFallback(w http.ResponseWriter, r *http.Request) bool {
	if !isSPACandidate(r) {
		return false
	}
	return s.serveSpaIndex(w, r)
}

func isSPACandidate(r *http.Request) bool {
	if r == nil {
		return false
	}
	pathname := r.URL.Path
	if pathname == "" || !strings.HasPrefix(pathname, "/") || strings.Contains(pathname, "..") || strings.Contains(pathname, "\\") {
		return false
	}
	if isSpaRoute(pathname) {
		return true
	}
	if pathname == "/downloads" || strings.HasPrefix(pathname, "/downloads/") ||
		strings.HasPrefix(pathname, "/assets/") || path.Ext(pathname) != "" {
		return false
	}
	accept := strings.ToLower(r.Header.Get("Accept"))
	return strings.Contains(accept, "text/html")
}

// serveDownload 从 WS_DOWNLOAD_DIR 下发桌面安装包（autoai.dmg / autoai-setup.exe）。
// 没配目录或文件不存在时返回 false，继续走前端静态目录与 SPA。
func (s *Server) serveDownload(w http.ResponseWriter, r *http.Request) bool {
	dir := strings.TrimSpace(s.ctx.Config.DownloadDir)
	if dir == "" {
		return false
	}
	name := path.Base(r.URL.Path)
	if name == "" || name == "." || name == "/" || strings.Contains(name, "..") {
		return false
	}
	full := filepath.Join(dir, name)
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		return false
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeFile(w, r, full)
	return true
}

// serveSpaIndex 下发 SPA 入口。index.html 禁止缓存，避免部署后仍加载旧 hash JS。
func (s *Server) serveSpaIndex(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	return s.serveStaticFile(w, r, "index.html")
}

// serveStaticFile 从静态源读取并下发单个文件；不存在时返回 false。
func (s *Server) serveStaticFile(w http.ResponseWriter, r *http.Request, name string) bool {
	if s.static == nil {
		return false
	}
	file, err := s.static.Open(name)
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		return false
	}
	seeker, ok := file.(io.ReadSeeker)
	if !ok {
		return false
	}
	if strings.HasPrefix(r.URL.Path, "/downloads/") {
		w.Header().Set("Content-Disposition", `attachment; filename="`+path.Base(name)+`"`)
	}
	http.ServeContent(w, r, path.Base(name), info.ModTime(), seeker)
	return true
}

func isSpaRoute(pathname string) bool {
	if pathname == "/" || pathname == "/login" || pathname == "/work" || pathname == "/plugin" || pathname == "/admin" || pathname == "/settings/models" {
		return true
	}
	if strings.HasPrefix(pathname, "/work/") || strings.HasPrefix(pathname, "/plugin/") || strings.HasPrefix(pathname, "/admin/") {
		return true
	}
	return false
}

// staticRelPath 把 URL 路径转成静态源内的相对路径（fs.FS 语义：无前导斜杠、无 ..）。
func staticRelPath(pathname string) (string, bool) {
	rel := strings.TrimPrefix(pathname, "/")
	if rel == "" || strings.Contains(rel, "\x00") {
		return "", false
	}
	clean := path.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || !fs.ValidPath(clean) {
		return "", false
	}
	return clean, true
}
