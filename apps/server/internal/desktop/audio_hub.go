package desktop

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// AudioCap 设备心跳 capabilities：本机声卡 loopback（autoai-runtime）。
const AudioCap = "audio"

const audioDialTimeout = 15 * time.Second

// VoiceAttacher 把设备音频 WS 挂到会话 /ws/voice Hub（由装配层注入 voice.Hub.AttachClient）。
type VoiceAttacher func(ctx context.Context, sessionID, userID string, conn *websocket.Conn) error

// audioHub 设备 loopback：Host 下发 runtime.audio.open，设备拨 /ws/device/audio，再挂入 VoiceAttacher。
type audioHub struct {
	reg     *DeviceRegistry
	attach  VoiceAttacher
	mu      sync.Mutex
	pending map[string]*audioPair
	active  map[string]*audioPair // sessionID → pair
}

type audioPair struct {
	sid            string
	userID         string
	deviceID       string
	sessionID      string
	captureDevice  string
	playbackDevice string
	ready          chan *websocket.Conn
	done           chan struct{}
	cancel         chan struct{}
	cancelOnce     sync.Once
	doneOnce       sync.Once
	deviceMu       sync.Mutex
	device         *websocket.Conn
}

func newAudioHub(reg *DeviceRegistry) *audioHub {
	return &audioHub{
		reg:     reg,
		pending: map[string]*audioPair{},
		active:  map[string]*audioPair{},
	}
}

func (h *audioHub) SetAttacher(fn VoiceAttacher) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.attach = fn
	h.mu.Unlock()
}

func (p *audioPair) abort() {
	p.cancelOnce.Do(func() { close(p.cancel) })
	p.deviceMu.Lock()
	if p.device != nil {
		_ = p.device.Close()
	}
	p.deviceMu.Unlock()
	p.finish()
}

func (p *audioPair) finish() {
	p.doneOnce.Do(func() { close(p.done) })
}

// Open 向设备下发 runtime.audio.open，等待拨入后挂到 Voice Hub；成功返回 sid。
func (h *audioHub) Open(ctx context.Context, userID, deviceID, sessionID, captureDevice, playbackDevice string) (string, error) {
	if h == nil {
		return "", fmt.Errorf("audio hub unavailable")
	}
	userID = strings.TrimSpace(userID)
	deviceID = strings.TrimSpace(deviceID)
	sessionID = strings.TrimSpace(sessionID)
	if userID == "" || deviceID == "" || sessionID == "" {
		return "", fmt.Errorf("userId, deviceId and sessionId required")
	}
	h.mu.Lock()
	attach := h.attach
	h.mu.Unlock()
	if attach == nil {
		return "", fmt.Errorf("voice attacher not configured")
	}
	info, ok := h.reg.Get(deviceID)
	if !ok || info.UserID != userID {
		return "", fmt.Errorf("device offline or not owned")
	}
	if !HasCapability(info.Capabilities, AudioCap) {
		return "", fmt.Errorf("device missing audio capability; upgrade autoai-runtime")
	}
	push := h.reg.Push(deviceID)
	if push == nil {
		return "", fmt.Errorf("device offline")
	}

	h.CloseSession(sessionID)

	pair := &audioPair{
		sid:            newSID(),
		userID:         userID,
		deviceID:       deviceID,
		sessionID:      sessionID,
		captureDevice:  strings.TrimSpace(captureDevice),
		playbackDevice: strings.TrimSpace(playbackDevice),
		ready:          make(chan *websocket.Conn, 1),
		done:           make(chan struct{}),
		cancel:         make(chan struct{}),
	}

	h.mu.Lock()
	h.pending[pair.sid] = pair
	h.active[sessionID] = pair
	h.mu.Unlock()

	msg := map[string]any{
		"type":      "runtime.audio.open",
		"sid":       pair.sid,
		"sessionId": sessionID,
		"path":      "/ws/device/audio?sid=" + pair.sid,
	}
	if pair.captureDevice != "" {
		msg["captureDevice"] = pair.captureDevice
	}
	if pair.playbackDevice != "" {
		msg["playbackDevice"] = pair.playbackDevice
	}
	if err := push(msg); err != nil {
		h.forget(pair)
		return "", err
	}

	var device *websocket.Conn
	select {
	case device = <-pair.ready:
	case <-pair.cancel:
		h.forget(pair)
		return "", fmt.Errorf("audio open cancelled")
	case <-ctx.Done():
		pair.abort()
		h.forget(pair)
		return "", ctx.Err()
	case <-time.After(audioDialTimeout):
		pair.abort()
		h.forget(pair)
		return "", fmt.Errorf("device did not open audio channel")
	}

	pair.deviceMu.Lock()
	pair.device = device
	pair.deviceMu.Unlock()
	go func() {
		defer pair.finish()
		defer h.forget(pair)
		_ = attach(context.Background(), sessionID, userID, device)
		_ = device.Close()
	}()
	return pair.sid, nil
}

// ActiveSession 该会话是否已有 loopback（含 pending 拨入中）。
func (h *audioHub) ActiveSession(sessionID string) (deviceID, sid string, ok bool) {
	if h == nil {
		return "", "", false
	}
	sessionID = strings.TrimSpace(sessionID)
	h.mu.Lock()
	defer h.mu.Unlock()
	if p := h.active[sessionID]; p != nil {
		return p.deviceID, p.sid, true
	}
	for _, p := range h.pending {
		if p != nil && p.sessionID == sessionID {
			return p.deviceID, p.sid, true
		}
	}
	return "", "", false
}

// CloseSession 结束该会话的 loopback。
func (h *audioHub) CloseSession(sessionID string) {
	if h == nil {
		return
	}
	sessionID = strings.TrimSpace(sessionID)
	h.mu.Lock()
	pair := h.active[sessionID]
	delete(h.active, sessionID)
	if pair != nil {
		delete(h.pending, pair.sid)
	}
	h.mu.Unlock()
	if pair == nil {
		return
	}
	pair.abort()
	if push := h.reg.Push(pair.deviceID); push != nil {
		_ = push(map[string]any{"type": "runtime.audio.close", "sid": pair.sid, "sessionId": pair.sessionID})
	}
	<-pair.done
}

// AttachDevice 设备拨入 /ws/device/audio。
func (h *audioHub) AttachDevice(conn *websocket.Conn, userID, runtimeDevice, sid string) error {
	sid = strings.TrimSpace(sid)
	h.mu.Lock()
	pair := h.pending[sid]
	if pair != nil {
		delete(h.pending, sid)
	}
	h.mu.Unlock()
	if pair == nil {
		return fmt.Errorf("unknown audio session")
	}
	if pair.userID != userID || (runtimeDevice != "" && runtimeDevice != pair.deviceID) {
		return fmt.Errorf("audio session does not belong to this device")
	}
	select {
	case pair.ready <- conn:
	default:
		return fmt.Errorf("audio session no longer waiting")
	}
	select {
	case <-pair.done:
	case <-pair.cancel:
	}
	return nil
}

// DropDevice 设备离线时收掉相关 loopback。
func (h *audioHub) DropDevice(deviceID string) {
	if h == nil {
		return
	}
	deviceID = strings.TrimSpace(deviceID)
	h.mu.Lock()
	var pairs []*audioPair
	for sid, p := range h.pending {
		if p != nil && p.deviceID == deviceID {
			pairs = append(pairs, p)
			delete(h.pending, sid)
		}
	}
	for sid, p := range h.active {
		if p != nil && p.deviceID == deviceID {
			pairs = append(pairs, p)
			delete(h.active, sid)
		}
	}
	h.mu.Unlock()
	for _, p := range pairs {
		p.abort()
	}
}

func (h *audioHub) forget(pair *audioPair) {
	if h == nil || pair == nil {
		return
	}
	h.mu.Lock()
	delete(h.pending, pair.sid)
	if h.active[pair.sessionID] == pair {
		delete(h.active, pair.sessionID)
	}
	h.mu.Unlock()
}
