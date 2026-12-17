package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// ErrDeviceOffline 客户端设备当前没有连上网关（未登记或心跳超时）：这是设备状态，调用方按「离线」展示。
var ErrDeviceOffline = errors.New("设备未在线")

// DevicePush 向已登记桌面客户端的控制面连接推送 JSON 消息。
type DevicePush func(msg any) error

// 设备种类：连上 /ws/device 的 autoai-runtime（本机 / SSH / 平台内置 Linux 等，登记后同构）。
const (
	DeviceKindClient = "client"
)

// DeviceInfo 一个连上 /ws/device、可承接工作空间的执行目标。
type DeviceInfo struct {
	DeviceID      string    `json:"deviceId"`
	UserID        string    `json:"userId"`
	Kind          string    `json:"kind"`
	OS            string    `json:"os"`
	Arch          string    `json:"arch,omitempty"`
	Version       string    `json:"version,omitempty"`
	Hostname      string    `json:"hostname"`
	Capabilities  []string  `json:"capabilities"`
	WorkspaceRoot string    `json:"workspaceRoot"`
	CDPPort       int       `json:"cdpPort,omitempty"`
	LastSeen      time.Time `json:"lastSeen"`
}

// 选为工作空间时设备必须具备的能力。
var workspaceRequiredCaps = []string{"exec", "fs", "pty"}

// HasWorkspaceCaps 是否具备成为工作空间的全部能力。
func HasWorkspaceCaps(caps []string) bool {
	have := map[string]bool{}
	for _, c := range caps {
		have[strings.ToLower(strings.TrimSpace(c))] = true
	}
	for _, need := range workspaceRequiredCaps {
		if !have[need] {
			return false
		}
	}
	return true
}

type deviceEntry struct {
	info DeviceInfo
	push DevicePush
	// kick 关闭该设备控制面 WebSocket（解绑时调用，避免心跳再登记回来）。
	kick func()
}

// DeviceRegistry 维护「用户 → 在线设备」与 PTY / exec / fs / 远控通道中继。
type DeviceRegistry struct {
	mu         sync.Mutex
	byID       map[string]*deviceEntry
	ptys       map[string]*relayPty  // ptyId → 中继
	procs      map[string]*relayProc // procId → 管道进程中继
	rpcWait    map[string]chan map[string]any
	cdpBridges map[string]*CDPBridgeConn
	rc         *rcHub
	audio      *audioHub
	live       *liveHub
}

// NewDeviceRegistry 构造空设备表。
func NewDeviceRegistry() *DeviceRegistry {
	r := &DeviceRegistry{
		byID:       map[string]*deviceEntry{},
		ptys:       map[string]*relayPty{},
		procs:      map[string]*relayProc{},
		rpcWait:    map[string]chan map[string]any{},
		cdpBridges: map[string]*CDPBridgeConn{},
	}
	r.rc = newRCHub(r)
	r.audio = newAudioHub(r)
	r.live = newLiveHub(r)
	return r
}

// Upsert 登记或刷新一台在线设备，并绑定控制面推送函数。
// 设备从离线变为在线（新建条目或 push 首次绑定）时清扫残留 Cursor ACP；
// 心跳刷新不杀进程，避免打断进行中的回合。
func (r *DeviceRegistry) Upsert(info DeviceInfo, push DevicePush) {
	if r == nil {
		return
	}
	id := strings.TrimSpace(info.DeviceID)
	uid := strings.TrimSpace(info.UserID)
	if id == "" || uid == "" {
		return
	}
	info.DeviceID = id
	info.UserID = uid
	info.LastSeen = time.Now()
	r.mu.Lock()
	ent := r.byID[id]
	cameOnline := ent == nil || ent.push == nil
	if ent == nil {
		ent = &deviceEntry{}
		r.byID[id] = ent
	}
	ent.info = info
	if push != nil {
		ent.push = push
	}
	r.mu.Unlock()
	if cameOnline && push != nil {
		_ = push(map[string]any{"type": "runtime.exec.killTagged", "key": CursorACPSessionEnvKey, "value": ""})
	}
}

// Touch 刷新心跳时间。
func (r *DeviceRegistry) Touch(deviceID string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if d := r.byID[strings.TrimSpace(deviceID)]; d != nil {
		d.info.LastSeen = time.Now()
	}
}

// AddCapability 给在线设备补一条能力（如 desktop.ensure 成功后补 rc2）；已有则不变。
func (r *DeviceRegistry) AddCapability(deviceID, name string) {
	if r == nil {
		return
	}
	deviceID = strings.TrimSpace(deviceID)
	name = strings.TrimSpace(name)
	if deviceID == "" || name == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ent := r.byID[deviceID]
	if ent == nil {
		return
	}
	if HasCapability(ent.info.Capabilities, name) {
		return
	}
	ent.info.Capabilities = append(append([]string(nil), ent.info.Capabilities...), name)
	ent.info.LastSeen = time.Now()
}

// SetKick 绑定「踢下线」回调（通常关闭 /ws/device 连接）；仅已登记设备可绑。
// 心跳会再次调用，只替换、不关当前连接。
func (r *DeviceRegistry) SetKick(deviceID string, kick func()) {
	if r == nil || kick == nil {
		return
	}
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ent := r.byID[deviceID]
	if ent == nil {
		return
	}
	ent.kick = kick
}

// StealKick 取出并清空 kick，供另一根控制面接管时关掉旧连接。
func (r *DeviceRegistry) StealKick(deviceID string) func() {
	if r == nil {
		return nil
	}
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ent := r.byID[deviceID]
	if ent == nil {
		return nil
	}
	old := ent.kick
	ent.kick = nil
	return old
}

// Kick 关闭设备控制面连接并 Remove；用于用户解绑。
func (r *DeviceRegistry) Kick(deviceID string) {
	if r == nil {
		return
	}
	deviceID = strings.TrimSpace(deviceID)
	r.mu.Lock()
	ent := r.byID[deviceID]
	var kick func()
	if ent != nil {
		kick = ent.kick
	}
	r.mu.Unlock()
	if kick != nil {
		kick()
	}
	r.Remove(deviceID)
}

// Remove 设备下线并关闭其上中继的 PTY / 管道进程。
func (r *DeviceRegistry) Remove(deviceID string) {
	if r == nil {
		return
	}
	deviceID = strings.TrimSpace(deviceID)
	r.mu.Lock()
	delete(r.byID, deviceID)
	r.mu.Unlock()
	r.DropStreams(deviceID)
}

// DropStreams 结束该设备名下全部 PTY、管道进程与远控会话：控制连接断开或被新连接接管时，
// 目标侧运行时已结束这些进程，网关侧据此让读写方立即感知退出。
func (r *DeviceRegistry) DropStreams(deviceID string) {
	if r == nil {
		return
	}
	deviceID = strings.TrimSpace(deviceID)
	r.mu.Lock()
	var ptys []*relayPty
	for id, p := range r.ptys {
		if p != nil && p.deviceID == deviceID {
			ptys = append(ptys, p)
			delete(r.ptys, id)
		}
	}
	var procs []*relayProc
	for id, p := range r.procs {
		if p != nil && p.deviceID == deviceID {
			procs = append(procs, p)
			delete(r.procs, id)
		}
	}
	r.mu.Unlock()
	for _, p := range ptys {
		p.forceClose()
	}
	for _, p := range procs {
		p.markExit(fmt.Errorf("执行目标控制连接已断开: %s", deviceID))
	}
	if r.rc != nil {
		r.rc.DropDevice(deviceID)
		r.audio.DropDevice(deviceID)
		r.live.DropDevice(deviceID)
	}
}

// ListByUser 返回该用户当前仍在线的客户端设备（有活控制通道，且 90s 内有心跳/登记）。
func (r *DeviceRegistry) ListByUser(userID string) []DeviceInfo {
	if r == nil {
		return nil
	}
	userID = strings.TrimSpace(userID)
	cutoff := time.Now().Add(-90 * time.Second)
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]DeviceInfo, 0)
	for _, d := range r.byID {
		if d == nil || d.info.UserID != userID || d.push == nil || d.info.Kind != DeviceKindClient {
			continue
		}
		if d.info.LastSeen.Before(cutoff) {
			continue
		}
		out = append(out, d.info)
	}
	return out
}

// Get 按 deviceId 取设备。
func (r *DeviceRegistry) Get(deviceID string) (DeviceInfo, bool) {
	if r == nil {
		return DeviceInfo{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.byID[strings.TrimSpace(deviceID)]
	if d == nil {
		return DeviceInfo{}, false
	}
	return d.info, true
}

// Push 返回向该设备推送的函数。
func (r *DeviceRegistry) Push(deviceID string) DevicePush {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.byID[strings.TrimSpace(deviceID)]
	if d == nil {
		return nil
	}
	return d.push
}

// ResolveOnlineDevice 按 Target.Ref 解析在线客户端（远控调试机只需在线）。
func (r *DeviceRegistry) ResolveOnlineDevice(userID string, target Target) (DeviceInfo, error) {
	userID = strings.TrimSpace(userID)
	ref := strings.TrimSpace(target.Ref)
	if ref == "" {
		return DeviceInfo{}, fmt.Errorf("请选择一台设备")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.byID[ref]
	if d == nil || d.info.UserID != userID || d.push == nil || d.info.Kind != DeviceKindClient {
		return DeviceInfo{}, fmt.Errorf("%w: %s", ErrDeviceOffline, ref)
	}
	cutoff := time.Now().Add(-90 * time.Second)
	if d.info.LastSeen.Before(cutoff) {
		return DeviceInfo{}, fmt.Errorf("%w（心跳超时）: %s", ErrDeviceOffline, ref)
	}
	return d.info, nil
}

// ResolveClientDevice 按 Target.Ref 解析在线且具备工作空间能力的客户端。
func (r *DeviceRegistry) ResolveClientDevice(userID string, target Target) (DeviceInfo, error) {
	info, err := r.ResolveOnlineDevice(userID, target)
	if err != nil {
		return DeviceInfo{}, err
	}
	if !HasWorkspaceCaps(info.Capabilities) {
		return DeviceInfo{}, fmt.Errorf("该设备是远控调试机，不能作为工作环境: %s", info.DeviceID)
	}
	return info, nil
}

// WaitOnline 等待设备连上控制面并完成登记；超时返回离线错误。
func (r *DeviceRegistry) WaitOnline(ctx context.Context, deviceID string, timeout time.Duration) error {
	if r == nil {
		return fmt.Errorf("device registry is required")
	}
	deviceID = strings.TrimSpace(deviceID)
	deadline := time.Now().Add(timeout)
	for {
		if r.Push(deviceID) != nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w：执行目标运行时未连回网关: %s", ErrDeviceOffline, deviceID)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// BeginRPC 向客户端推送一条请求并等待对应 requestId 的结果；ctx 取消时立刻返回。
func (r *DeviceRegistry) BeginRPC(ctx context.Context, deviceID string, msg map[string]any, timeout time.Duration) (map[string]any, error) {
	if r == nil {
		return nil, fmt.Errorf("device registry is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	push := r.Push(deviceID)
	if push == nil {
		return nil, fmt.Errorf("设备控制通道不可用: %s", deviceID)
	}
	reqID, _ := msg["requestId"].(string)
	reqID = strings.TrimSpace(reqID)
	if reqID == "" {
		reqID = fmt.Sprintf("r-%d", time.Now().UnixNano())
		msg["requestId"] = reqID
	}
	ch := make(chan map[string]any, 1)
	r.mu.Lock()
	if r.rpcWait == nil {
		r.rpcWait = map[string]chan map[string]any{}
	}
	r.rpcWait[reqID] = ch
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.rpcWait, reqID)
		r.mu.Unlock()
	}()
	if err := push(msg); err != nil {
		return nil, err
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case res := <-ch:
		return res, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("设备 RPC 已取消: %w", ctx.Err())
	case <-timer.C:
		return nil, fmt.Errorf("等待设备响应超时: %s", reqID)
	}
}

// HandleRPCResult 客户端回传 exec/fs 等 RPC 结果。
func (r *DeviceRegistry) HandleRPCResult(requestID string, msg map[string]any) {
	if r == nil {
		return
	}
	requestID = strings.TrimSpace(requestID)
	r.mu.Lock()
	ch := r.rpcWait[requestID]
	r.mu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- msg:
	default:
	}
}

func (r *DeviceRegistry) registerPty(p *relayPty) {
	if r == nil || p == nil {
		return
	}
	r.mu.Lock()
	r.ptys[p.id] = p
	r.mu.Unlock()
}

func (r *DeviceRegistry) unregisterPty(id string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	delete(r.ptys, strings.TrimSpace(id))
	r.mu.Unlock()
}

func (r *DeviceRegistry) ptyByID(id string) *relayPty {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ptys[strings.TrimSpace(id)]
}

// HandlePtyOutput 客户端上报的 PTY 输出（base64）。
func (r *DeviceRegistry) HandlePtyOutput(ptyID, b64 string) {
	p := r.ptyByID(ptyID)
	if p == nil {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) == 0 {
		return
	}
	p.writeOut(raw)
}

// HandlePtyExit 客户端上报 PTY 退出。
func (r *DeviceRegistry) HandlePtyExit(ptyID string) {
	p := r.ptyByID(ptyID)
	if p == nil {
		return
	}
	p.markExit()
}

// HandlePtyOpened 客户端确认 PTY 已起。
func (r *DeviceRegistry) HandlePtyOpened(ptyID string) {
	p := r.ptyByID(ptyID)
	if p == nil {
		return
	}
	p.signalOpened(nil)
}

// HandlePtyOpenError 客户端开 PTY 失败。
func (r *DeviceRegistry) HandlePtyOpenError(ptyID, message string) {
	p := r.ptyByID(ptyID)
	if p == nil {
		return
	}
	if strings.TrimSpace(message) == "" {
		message = "客户端打开 PTY 失败"
	}
	p.signalOpened(fmt.Errorf("%s", message))
}

// ServeRCViewer 承接浏览器远控连接（/ws/rc），阻塞到会话结束。
func (r *DeviceRegistry) ServeRCViewer(conn *websocket.Conn, userID, deviceID string) {
	r.rc.ServeViewer(conn, userID, deviceID)
}

// AttachRC 承接设备拨入的远控数据通道（/ws/device/rc），阻塞到会话结束。
func (r *DeviceRegistry) AttachRC(conn *websocket.Conn, userID, runtimeDevice, sid string) error {
	return r.rc.AttachDevice(conn, userID, runtimeDevice, sid)
}

// SetVoiceAttacher 注入 /ws/voice Hub 挂接（本机 loopback）。
func (r *DeviceRegistry) SetVoiceAttacher(fn VoiceAttacher) {
	if r == nil || r.audio == nil {
		return
	}
	r.audio.SetAttacher(fn)
}

// OpenVoiceLoopback 下发 runtime.audio.open 并挂入语音 Hub。
func (r *DeviceRegistry) OpenVoiceLoopback(ctx context.Context, userID, deviceID, sessionID, captureDevice, playbackDevice string) (string, error) {
	if r == nil || r.audio == nil {
		return "", fmt.Errorf("audio hub unavailable")
	}
	return r.audio.Open(ctx, userID, deviceID, sessionID, captureDevice, playbackDevice)
}

// CloseVoiceLoopback 结束会话 loopback。
func (r *DeviceRegistry) CloseVoiceLoopback(sessionID string) {
	if r == nil || r.audio == nil {
		return
	}
	r.audio.CloseSession(sessionID)
}

// VoiceLoopbackActive 会话是否已接通本机声卡 loopback。
func (r *DeviceRegistry) VoiceLoopbackActive(sessionID string) (deviceID, sid string, ok bool) {
	if r == nil || r.audio == nil {
		return "", "", false
	}
	return r.audio.ActiveSession(sessionID)
}

// AttachAudio 承接设备拨入的音频数据通道（/ws/device/audio）。
func (r *DeviceRegistry) AttachAudio(conn *websocket.Conn, userID, runtimeDevice, sid string) error {
	if r == nil || r.audio == nil {
		return fmt.Errorf("audio hub unavailable")
	}
	return r.audio.AttachDevice(conn, userID, runtimeDevice, sid)
}
