// Package voice 提供会话级全双工语音媒体面：客户端 /ws/voice ↔ 上游 STS/级联。
package voice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"autoai/agent/internal/kernel"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// SessionHooks 平台回调：读会话 LLM_*（Realtime）、拼人设、推 v4 控制事件、交接进 Bot 回合。
type SessionHooks interface {
	SessionOwner(sessionID string) (userID string, ok bool)
	VoiceEnv(ctx context.Context, userID, sessionID string) (map[string]string, error)
	VoiceInstructions(ctx context.Context, userID, sessionID string) string
	PushVoiceEvent(sessionID, userID, typ string, data map[string]any)
	// IngestHandoff 以 voice_handoff Beat 开独立回合（忙则等闲，不 Steer）；返回 runID。
	IngestHandoff(ctx context.Context, sessionID, text string) (runID string, err error)
}

// LiveAudio 活会话占用这条会话的麦克风，不再另开 ask_bot 上游。
type LiveAudio struct {
	Write  func(pcm []byte)
	Commit func()
	Barge  func()
}

// Hub 按 sessionId 维护 VoiceBridge。
type Hub struct {
	hooks     SessionHooks
	mu        sync.Mutex
	byID      map[string]*Bridge
	liveAudio map[string]*LiveAudio
}

// NewHub 创建语音中枢。
func NewHub(hooks SessionHooks) *Hub {
	return &Hub{hooks: hooks, byID: map[string]*Bridge{}}
}

// AttachClient 把已鉴权的客户端 WS 挂到会话 VoiceBridge。
func (h *Hub) AttachClient(ctx context.Context, sessionID, userID string, conn *websocket.Conn) error {
	sessionID = strings.TrimSpace(sessionID)
	userID = strings.TrimSpace(userID)
	if sessionID == "" || userID == "" || conn == nil {
		return errors.New("sessionId, userId and conn required")
	}
	if owner, ok := h.hooks.SessionOwner(sessionID); ok && owner != "" && owner != userID {
		return errors.New("session not owned by user")
	}
	env, err := h.hooks.VoiceEnv(ctx, userID, sessionID)
	if err != nil {
		return err
	}
	cfg, err := ConfigFromEnv(env)
	if err != nil {
		return err
	}

	h.mu.Lock()
	br := h.byID[sessionID]
	if br != nil && br.isClosed() {
		delete(h.byID, sessionID)
		br = nil
	}
	if br == nil {
		br = newBridge(h, sessionID, userID, cfg, h.hooks)
		h.byID[sessionID] = br
	} else {
		br.updateConfig(cfg)
	}
	h.mu.Unlock()

	return br.serveClient(ctx, conn)
}

// CloseSession 结束会话上的语音桥。
func (h *Hub) CloseSession(sessionID string) {
	h.mu.Lock()
	br := h.byID[sessionID]
	delete(h.byID, sessionID)
	h.mu.Unlock()
	if br != nil {
		br.close()
	}
}

// SetLiveAudio 把该会话的麦克风转到活会话。已有语音上游先关掉，避免占住唯一的 duplex 名额。
func (h *Hub) SetLiveAudio(sessionID string, tap *LiveAudio) {
	if h == nil {
		return
	}
	sessionID = strings.TrimSpace(sessionID)
	h.mu.Lock()
	if h.liveAudio == nil {
		h.liveAudio = map[string]*LiveAudio{}
	}
	if tap == nil {
		delete(h.liveAudio, sessionID)
	} else {
		h.liveAudio[sessionID] = tap
	}
	br := h.byID[sessionID]
	h.mu.Unlock()
	if br == nil {
		return
	}
	br.setLiveAudio(tap)
	if tap != nil {
		br.suspendUpstream()
	}
}

// ClearLiveAudio 交还麦克风。仍有客户端时重新打开原来的语音上游。
func (h *Hub) ClearLiveAudio(ctx context.Context, sessionID string) {
	if h == nil {
		return
	}
	sessionID = strings.TrimSpace(sessionID)
	h.mu.Lock()
	delete(h.liveAudio, sessionID)
	br := h.byID[sessionID]
	h.mu.Unlock()
	if br == nil {
		return
	}
	br.setLiveAudio(nil)
	if br.hasClients() {
		_ = br.ensureUpstream(ctx, br.cfgCopy())
	}
}

// BroadcastBinary 把上游音频推给该会话的语音客户端。
func (h *Hub) BroadcastBinary(sessionID string, chunk []byte) {
	if h == nil || len(chunk) == 0 {
		return
	}
	h.mu.Lock()
	br := h.byID[strings.TrimSpace(sessionID)]
	h.mu.Unlock()
	if br != nil {
		br.broadcastBinary(chunk)
	}
}

func (h *Hub) dropBridge(sessionID string, br *Bridge) {
	if h == nil || br == nil {
		return
	}
	h.mu.Lock()
	if h.byID[sessionID] == br {
		delete(h.byID, sessionID)
	}
	h.mu.Unlock()
}

// Config 上游语音推理配置（来自主 bot 会话 LLM_*；Realtime 协议）。
type Config struct {
	ProviderID   string
	Protocol     string
	BaseURL      string
	Model        string
	APIKey       string
	InputCodec   string
	OutputCodec  string
	Voice        string
	Instructions string
	// Tools 为空时上游仍声明 ask_bot。活会话传入桌面动作工具。
	Tools []map[string]any
	// HoldResponse 让 server_vad 只切段，不自动 response.create。活会话先送最新画面再开回合。
	HoldResponse bool
}

// IsRealtimeProtocol 主 bot 协议是否可开通话 / 快速模式 Realtime。
func IsRealtimeProtocol(protocol string) bool {
	return kernel.IsRealtimeModelProtocol(protocol)
}

// ConfigFromEnv 从会话 LLM_* 解析通话上游（与 LLM Switch 主模型同一套）。
func ConfigFromEnv(env map[string]string) (Config, error) {
	if env == nil {
		env = map[string]string{}
	}
	protocol := strings.TrimSpace(env[kernel.KeyModelProtocol])
	cfg := Config{
		ProviderID:  strings.TrimSpace(env[kernel.KeyModelProviderID]),
		Protocol:    protocol,
		BaseURL:     strings.TrimSpace(env[kernel.KeyModelBaseURL]),
		Model:       strings.TrimSpace(env[kernel.KeyModel]),
		APIKey:      strings.TrimSpace(env[kernel.KeyModelAPIKey]),
		InputCodec:  "pcm16@16k",
		OutputCodec: "pcm16@24k",
	}
	if !IsRealtimeProtocol(cfg.Protocol) {
		return cfg, errors.New("主 bot 需为 Realtime 协议：当前主 bot 模型（助手设置的「主 bot 模型」，未选择时为网关默认模型 LLM_*）不是 Realtime 协议")
	}
	if cfg.BaseURL == "" {
		return cfg, errors.New("LLM_BASE_URL 为空：当前主 bot 模型（助手设置的「主 bot 模型」，未选择时为网关默认模型 LLM_*）没有填 Realtime 的 wss 地址")
	}
	return cfg, nil
}

// Bridge 单会话媒体桥：若干客户端 ↔ 一个上游适配器。
type Bridge struct {
	hub       *Hub
	sessionID string
	userID    string
	hooks     SessionHooks

	mu             sync.Mutex
	cfg            Config
	closed         bool
	clients        map[*websocket.Conn]struct{}
	up             Upstream
	callID         string
	lastUserFinal  string
	activeHandoff  *HandoffJob
	pendingHandoff *pendingHandoff
	baseInstruct   string
	live           *LiveAudio
	upGen          uint64
}

func newBridge(hub *Hub, sessionID, userID string, cfg Config, hooks SessionHooks) *Bridge {
	return &Bridge{
		hub:       hub,
		sessionID: sessionID,
		userID:    userID,
		hooks:     hooks,
		cfg:       cfg,
		clients:   map[*websocket.Conn]struct{}{},
		callID:    uuid.NewString(),
	}
}

func (b *Bridge) isClosed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closed
}

func (b *Bridge) updateConfig(cfg Config) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cfg = cfg
}

func (b *Bridge) serveClient(ctx context.Context, conn *websocket.Conn) error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return errors.New("voice bridge closed")
	}
	first := len(b.clients) == 0
	b.clients[conn] = struct{}{}
	cfg := b.cfg
	b.mu.Unlock()

	defer func() {
		b.mu.Lock()
		delete(b.clients, conn)
		empty := len(b.clients) == 0
		b.mu.Unlock()
		_ = conn.Close()
		if empty {
			b.finish("clients_gone")
		}
	}()

	if first {
		if tap := b.hub.liveTap(b.sessionID); tap != nil {
			b.setLiveAudio(tap)
		}
		if b.liveAudio() == nil {
			if err := b.ensureUpstream(ctx, cfg); err != nil {
				return err
			}
		}
		b.hooks.PushVoiceEvent(b.sessionID, b.userID, TypeSessionStarted, map[string]any{
			"callId":      b.callID,
			"protocol":    cfg.Protocol,
			"model":       cfg.Model,
			"providerId":  cfg.ProviderID,
			"inputCodec":  cfg.InputCodec,
			"outputCodec": cfg.OutputCodec,
		})
	}

	_ = conn.WriteJSON(map[string]any{
		"type": "voice.ready",
		"data": map[string]any{
			"callId":           b.callID,
			"protocol":         cfg.Protocol,
			"inputCodec":       cfg.InputCodec,
			"outputCodec":      cfg.OutputCodec,
			"inputSampleRate":  codecSampleRate(cfg.InputCodec, 16000),
			"outputSampleRate": codecSampleRate(cfg.OutputCodec, 24000),
		},
	})

	for {
		msgType, payload, err := conn.ReadMessage()
		if err != nil {
			return nil
		}
		switch msgType {
		case websocket.BinaryMessage:
			b.forwardInbound(payload)
		case websocket.TextMessage:
			b.handleClientControl(ctx, payload)
		}
	}
}

func (b *Bridge) handleClientControl(ctx context.Context, payload []byte) {
	var msg map[string]any
	if err := json.Unmarshal(payload, &msg); err != nil {
		return
	}
	typ, _ := msg["type"].(string)
	switch strings.TrimSpace(typ) {
	case "voice.barge_in", "barge_in":
		if tap := b.liveAudio(); tap != nil && tap.Barge != nil {
			tap.Barge()
			return
		}
		b.mu.Lock()
		up := b.up
		b.mu.Unlock()
		if up != nil {
			up.BargeIn()
		}
	case "voice.commit", "commit":
		if tap := b.liveAudio(); tap != nil && tap.Commit != nil {
			tap.Commit()
			return
		}
		b.mu.Lock()
		up := b.up
		b.mu.Unlock()
		if up != nil {
			up.Commit()
		}
	case "voice.close", "close":
		b.finish("client_close")
	default:
		slog.Debug("voice client control", "type", typ, "sessionId", b.sessionID)
	}
}

func (b *Bridge) forwardInbound(pcm []byte) {
	if tap := b.liveAudio(); tap != nil && tap.Write != nil {
		tap.Write(pcm)
		return
	}
	b.mu.Lock()
	up := b.up
	closed := b.closed
	b.mu.Unlock()
	if closed || up == nil {
		return
	}
	up.WriteAudio(pcm)
}

func (b *Bridge) liveAudio() *LiveAudio {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.live
}

func (b *Bridge) setLiveAudio(tap *LiveAudio) {
	b.mu.Lock()
	b.live = tap
	b.mu.Unlock()
}

func (b *Bridge) hasClients() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.clients) > 0
}

func (b *Bridge) cfgCopy() Config {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg
}

func (b *Bridge) suspendUpstream() {
	b.mu.Lock()
	b.upGen++
	up := b.up
	b.up = nil
	b.mu.Unlock()
	if up != nil {
		up.Close()
	}
}

func (h *Hub) liveTap(sessionID string) *LiveAudio {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.liveAudio[sessionID]
}

func (b *Bridge) ensureUpstream(ctx context.Context, cfg Config) error {
	if b.liveAudio() != nil {
		return nil
	}
	b.mu.Lock()
	if b.up != nil {
		b.mu.Unlock()
		return nil
	}
	b.mu.Unlock()

	if b.hooks != nil {
		cfg.Instructions = strings.TrimSpace(b.hooks.VoiceInstructions(ctx, b.userID, b.sessionID))
	}
	b.mu.Lock()
	openGen := b.upGen
	b.mu.Unlock()

	up, err := OpenUpstream(ctx, cfg, UpstreamCallbacks{
		OnAudio: func(chunk []byte) {
			b.broadcastBinary(chunk)
		},
		OnTranscript: func(role, text string, final bool) {
			text = strings.TrimSpace(text)
			if text == "" {
				return
			}
			if final && role == "user" {
				b.mu.Lock()
				b.lastUserFinal = text
				b.mu.Unlock()
			}
			b.hooks.PushVoiceEvent(b.sessionID, b.userID, TypeUtterance, map[string]any{
				"callId": b.callID,
				"role":   role,
				"text":   text,
				"final":  final,
			})
			// 快聊不自动 Ingest；交接由 Omni ask_bot 发起。
		},
		OnToolCall: func(callID, name, arguments string) {
			b.handleUpstreamToolCall(callID, name, arguments)
		},
		OnError: func(err error) {
			b.mu.Lock()
			stale := b.upGen != openGen
			b.mu.Unlock()
			if stale {
				return
			}
			slog.Warn("voice upstream", "sessionId", b.sessionID, "error", err)
			msg := err.Error()
			b.broadcastJSON(map[string]any{
				"type":    "voice.error",
				"message": msg,
			})
			b.finish("upstream_error:" + msg)
		},
	})
	if err != nil {
		return err
	}
	b.mu.Lock()
	closed := b.closed
	taken := b.upGen != openGen || b.live != nil
	if closed || taken {
		b.mu.Unlock()
		up.Close()
		if closed {
			return errors.New("voice bridge closed")
		}
		return nil
	}
	if b.up != nil {
		b.mu.Unlock()
		up.Close()
		return nil
	}
	b.up = up
	b.cfg = cfg
	b.baseInstruct = cfg.Instructions
	b.mu.Unlock()
	return nil
}

func (b *Bridge) handleUpstreamToolCall(callID, name, arguments string) {
	name = strings.TrimSpace(name)
	callID = strings.TrimSpace(callID)
	if !strings.EqualFold(name, AskBotToolName) {
		b.mu.Lock()
		up := b.up
		b.mu.Unlock()
		if up != nil && callID != "" {
			up.SubmitToolOutput(callID, "未知工具: "+name)
		}
		return
	}
	req := parseAskBotRequest(arguments)
	if err := b.requestHandoff(context.Background(), req, HandoffSourceOmniTool, callID); err != nil {
		slog.Warn("voice ask_bot", "sessionId", b.sessionID, "error", err)
	}
}

func parseAskBotRequest(arguments string) string {
	arguments = strings.TrimSpace(arguments)
	if arguments == "" {
		return ""
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(arguments), &obj); err == nil {
		for _, key := range []string{"request", "query", "text", "question"} {
			if s, ok := obj[key].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return arguments
}

func (b *Bridge) broadcastBinary(chunk []byte) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	clients := make([]*websocket.Conn, 0, len(b.clients))
	for c := range b.clients {
		clients = append(clients, c)
	}
	b.mu.Unlock()
	for _, c := range clients {
		_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := c.WriteMessage(websocket.BinaryMessage, chunk); err != nil {
			slog.Debug("voice client write", "error", err)
		}
	}
}

func (b *Bridge) broadcastJSON(payload map[string]any) {
	b.mu.Lock()
	clients := make([]*websocket.Conn, 0, len(b.clients))
	for c := range b.clients {
		clients = append(clients, c)
	}
	b.mu.Unlock()
	for _, c := range clients {
		_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := c.WriteJSON(payload); err != nil {
			slog.Debug("voice client json", "error", err)
		}
	}
}

func (b *Bridge) closeUpstream() {
	b.mu.Lock()
	up := b.up
	b.up = nil
	b.mu.Unlock()
	if up != nil {
		up.Close()
	}
}

// finish 收口通话：关上游与客户端，并从 Hub 摘掉，允许同一 session 再次拨打。
func (b *Bridge) finish(reason string) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	clients := make([]*websocket.Conn, 0, len(b.clients))
	for c := range b.clients {
		clients = append(clients, c)
	}
	b.clients = map[*websocket.Conn]struct{}{}
	up := b.up
	b.up = nil
	callID := b.callID
	b.mu.Unlock()

	if b.hub != nil {
		b.hub.dropBridge(b.sessionID, b)
	}
	for _, c := range clients {
		_ = c.Close()
	}
	if up != nil {
		up.Close()
	}
	if b.hooks != nil {
		data := map[string]any{"callId": callID, "reason": reason}
		if strings.HasPrefix(reason, "upstream_error:") {
			data["reason"] = "upstream_error"
			data["error"] = strings.TrimPrefix(reason, "upstream_error:")
		}
		b.hooks.PushVoiceEvent(b.sessionID, b.userID, TypeSessionEnded, data)
	}
}

func (b *Bridge) close() {
	b.finish("close")
}

// ServeHTTPUpgrade 供网关把 HTTP 升级为语音 WS 后交给 Hub（测试辅助）。
func ServeHTTPUpgrade(w http.ResponseWriter, r *http.Request, upgrader websocket.Upgrader, hub *Hub, sessionID, userID string) error {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return err
	}
	if err := hub.AttachClient(r.Context(), sessionID, userID, conn); err != nil {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, err.Error()), time.Now().Add(time.Second))
		_ = conn.Close()
		return fmt.Errorf("attach: %w", err)
	}
	return nil
}
