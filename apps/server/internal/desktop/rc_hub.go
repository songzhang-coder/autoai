package desktop

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// rcDialTimeout 下发 runtime.rc.open 后等待设备拨入数据通道的上限。
const rcDialTimeout = 10 * time.Second

// rcHub 远控数据通道：浏览器连 /ws/rc，设备按 sid 反向拨入 /ws/device/rc，配对后双向原样转发帧。
type rcHub struct {
	reg     *DeviceRegistry
	mu      sync.Mutex
	pending map[string]*rcPair
	active  map[string]map[string]*rcPair // deviceID → sid → pair
}

type rcPair struct {
	sid        string
	userID     string
	deviceID   string
	viewer     *websocket.Conn
	viewerMu   sync.Mutex
	device     *websocket.Conn
	deviceMu   sync.Mutex
	ready      chan *websocket.Conn
	done       chan struct{}
	cancel     chan struct{}
	cancelOnce sync.Once
}

func newRCHub(reg *DeviceRegistry) *rcHub {
	return &rcHub{reg: reg, pending: map[string]*rcPair{}, active: map[string]map[string]*rcPair{}}
}

func (p *rcPair) writeViewerJSON(v any) error {
	p.viewerMu.Lock()
	defer p.viewerMu.Unlock()
	if p.viewer == nil {
		return fmt.Errorf("viewer closed")
	}
	_ = p.viewer.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return p.viewer.WriteJSON(v)
}

func (p *rcPair) writeViewer(kind int, data []byte) error {
	p.viewerMu.Lock()
	defer p.viewerMu.Unlock()
	if p.viewer == nil {
		return fmt.Errorf("viewer closed")
	}
	_ = p.viewer.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return p.viewer.WriteMessage(kind, data)
}

func (p *rcPair) writeDevice(kind int, data []byte) error {
	p.deviceMu.Lock()
	defer p.deviceMu.Unlock()
	if p.device == nil {
		return fmt.Errorf("device closed")
	}
	_ = p.device.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return p.device.WriteMessage(kind, data)
}

func (p *rcPair) pingBoth() {
	deadline := time.Now().Add(5 * time.Second)
	p.viewerMu.Lock()
	if p.viewer != nil {
		_ = p.viewer.WriteControl(websocket.PingMessage, nil, deadline)
	}
	p.viewerMu.Unlock()
	p.deviceMu.Lock()
	if p.device != nil {
		_ = p.device.WriteControl(websocket.PingMessage, nil, deadline)
	}
	p.deviceMu.Unlock()
}

func (p *rcPair) abort() {
	p.cancelOnce.Do(func() {
		close(p.cancel)
	})
	p.closeEnds()
}

func (p *rcPair) closeEnds() {
	p.viewerMu.Lock()
	if p.viewer != nil {
		_ = p.viewer.Close()
	}
	p.viewerMu.Unlock()
	p.deviceMu.Lock()
	if p.device != nil {
		_ = p.device.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
		_ = p.device.Close()
	}
	p.deviceMu.Unlock()
}

func newSID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// rcPingPong 识别浏览器 HUD ping，生成同 t 的 pong 负载。
func rcPingPong(data []byte) (pong []byte, ok bool) {
	var msg struct {
		Type string          `json:"type"`
		T    json.RawMessage `json:"t"`
	}
	if json.Unmarshal(data, &msg) != nil || msg.Type != "ping" {
		return nil, false
	}
	t := msg.T
	if len(t) == 0 {
		t = json.RawMessage("null")
	}
	out := make([]byte, 0, 32+len(t))
	out = append(out, `{"type":"pong","t":`...)
	out = append(out, t...)
	out = append(out, '}')
	return out, true
}

// ServeViewer 承接一条浏览器远控连接直到任一端断开；deviceID 必须已通过归属与在线校验。
func (h *rcHub) ServeViewer(viewer *websocket.Conn, userID, deviceID string) {
	pair := &rcPair{
		sid:      newSID(),
		userID:   userID,
		deviceID: deviceID,
		viewer:   viewer,
		ready:    make(chan *websocket.Conn, 1),
		done:     make(chan struct{}),
		cancel:   make(chan struct{}),
	}
	defer close(pair.done)

	push := h.reg.Push(deviceID)
	if push == nil {
		_ = pair.writeViewerJSON(map[string]any{"type": "error", "code": "device_offline", "message": "设备未在线"})
		return
	}
	h.mu.Lock()
	h.pending[pair.sid] = pair
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.pending, pair.sid)
		if m := h.active[deviceID]; m != nil {
			delete(m, pair.sid)
			if len(m) == 0 {
				delete(h.active, deviceID)
			}
		}
		h.mu.Unlock()
	}()

	if err := push(map[string]any{
		"type": "runtime.rc.open",
		"sid":  pair.sid,
		"path": "/ws/device/rc?sid=" + pair.sid,
	}); err != nil {
		_ = pair.writeViewerJSON(map[string]any{"type": "error", "code": "device_offline", "message": err.Error()})
		return
	}

	// 信令下发 ICE（裸机 WebRTC 用）；云桌 hello.caps.webrtc=false，插件不走 RTC。
	ice := buildRCIcePayload()
	ice["type"] = "ice"
	_ = pair.writeViewerJSON(ice)

	var device *websocket.Conn
	select {
	case device = <-pair.ready:
	case <-pair.cancel:
		return
	case <-time.After(rcDialTimeout):
		_ = pair.writeViewerJSON(map[string]any{"type": "error", "code": "device_timeout", "message": "设备未建立远控通道，请确认客户端已升级到最新版本"})
		return
	}
	pair.deviceMu.Lock()
	pair.device = device
	pair.deviceMu.Unlock()
	defer device.Close()

	h.mu.Lock()
	delete(h.pending, pair.sid)
	if h.active[deviceID] == nil {
		h.active[deviceID] = map[string]*rcPair{}
	}
	h.active[deviceID][pair.sid] = pair
	h.mu.Unlock()

	stopPing := make(chan struct{})
	defer close(stopPing)
	go func() {
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stopPing:
				return
			case <-t.C:
				pair.pingBoth()
			}
		}
	}()

	upDone := make(chan struct{})
	go func() {
		defer close(upDone)
		for {
			kind, data, err := viewer.ReadMessage()
			if err != nil {
				pair.deviceMu.Lock()
				if pair.device != nil {
					_ = pair.device.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
					_ = pair.device.Close()
				}
				pair.deviceMu.Unlock()
				return
			}
			// HUD ping：转发给设备（新 runtime 可走端到端）；网关同时回 pong，保证旧设备也能出 ms。
			if kind == websocket.TextMessage {
				if pong, ok := rcPingPong(data); ok {
					_ = pair.writeDevice(kind, data)
					_ = pair.writeViewer(websocket.TextMessage, pong)
					continue
				}
			}
			if err := pair.writeDevice(kind, data); err != nil {
				_ = viewer.Close()
				return
			}
		}
	}()
	for {
		kind, data, err := device.ReadMessage()
		if err != nil {
			break
		}
		if err := pair.writeViewer(kind, data); err != nil {
			break
		}
	}
	_ = viewer.Close()
	<-upDone
}

// AttachDevice 设备拨入的数据通道按 sid 交给等待中的浏览器连接，阻塞到会话结束。
// runtimeDevice 非空（设备令牌连接）时必须与会话设备一致；Cookie 连接要求与会话同一用户。
func (h *rcHub) AttachDevice(conn *websocket.Conn, userID, runtimeDevice, sid string) error {
	sid = strings.TrimSpace(sid)
	h.mu.Lock()
	pair := h.pending[sid]
	if pair != nil {
		delete(h.pending, sid)
	}
	h.mu.Unlock()
	if pair == nil {
		return fmt.Errorf("unknown rc session")
	}
	if pair.userID != userID || (runtimeDevice != "" && runtimeDevice != pair.deviceID) {
		return fmt.Errorf("rc session does not belong to this device")
	}
	if info, ok := h.reg.Get(pair.deviceID); !ok || info.UserID != userID {
		return fmt.Errorf("rc session device mismatch")
	}
	select {
	case pair.ready <- conn:
	default:
		return fmt.Errorf("rc session no longer waiting")
	}
	<-pair.done
	return nil
}

// DropDevice 关闭该设备全部远控会话（控制面断开 / 接管时与 PTY 一并清理）。
func (h *rcHub) DropDevice(deviceID string) {
	if h == nil {
		return
	}
	deviceID = strings.TrimSpace(deviceID)
	h.mu.Lock()
	var pairs []*rcPair
	for sid, p := range h.pending {
		if p != nil && p.deviceID == deviceID {
			pairs = append(pairs, p)
			delete(h.pending, sid)
		}
	}
	for sid, p := range h.active[deviceID] {
		pairs = append(pairs, p)
		_ = sid
	}
	delete(h.active, deviceID)
	h.mu.Unlock()
	for _, p := range pairs {
		p.abort()
	}
}

// Notify 向该设备全部远控页推一条控制消息（如 AI 接管提示）。
func (h *rcHub) Notify(deviceID string, msg any) {
	h.mu.Lock()
	list := make([]*rcPair, 0, len(h.active[deviceID]))
	for _, p := range h.active[deviceID] {
		list = append(list, p)
	}
	h.mu.Unlock()
	for _, p := range list {
		_ = p.writeViewerJSON(msg)
	}
}
