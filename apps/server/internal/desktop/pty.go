package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// PtyReq 在工作空间内启动一条交互进程（平台不解释 argv 语义）。
type PtyReq struct {
	Argv []string
	Env  map[string]string
	Cwd  string
	Cols int
	Rows int
}

// ptyDetachGrace 无连接的 PTY 保留时长：页签关闭、页面刷新后附着方已不存在，超时即回收；期间重连则保留。
var ptyDetachGrace = 60 * time.Second

// PtySession 一条交互壳，可被浏览器 WebSocket 附着。
type PtySession struct {
	ID       string
	UserID   string
	DeviceID string

	mu          sync.Mutex
	io          PtyIO
	attached    *websocket.Conn
	attachGen   int
	writeMu     sync.Mutex
	closed      bool
	outputDone  chan struct{}
	releaseOnce sync.Once
	onClose     func()
	onDetached  func(gen int)
}

// PtyHub 按用户管理 PTY 会话。
type PtyHub struct {
	mgr  *Manager
	mu   sync.Mutex
	byID map[string]*PtySession
}

// NewPtyHub 构造 PTY 中心；mgr 用于 Ensure/Release。
func NewPtyHub(mgr *Manager) *PtyHub {
	return &PtyHub{
		mgr:  mgr,
		byID: map[string]*PtySession{},
	}
}

// Create 在指定工作空间起交互进程，返回可附着会话。
func (h *PtyHub) Create(ctx context.Context, userID, deviceID string, req PtyReq) (*PtySession, error) {
	if h == nil || h.mgr == nil {
		return nil, errors.New("runtime pty hub is required")
	}
	userID = strings.TrimSpace(userID)
	deviceID = strings.TrimSpace(deviceID)
	if userID == "" {
		return nil, errors.New("userId is required")
	}
	argv := sanitizeArgv(req.Argv)
	if len(argv) == 0 {
		return nil, errors.New("argv is required")
	}
	cols := req.Cols
	rows := req.Rows
	if cols < 1 {
		cols = 80
	}
	if rows < 1 {
		rows = 24
	}
	req.Argv = argv
	req.Cols = cols
	req.Rows = rows

	desk, err := h.mgr.Ensure(ctx, userID, deviceID)
	if err != nil {
		return nil, fmt.Errorf("ensure workspace: %w", err)
	}
	resolved := desk.Target().Ref
	io, err := desk.OpenPty(ctx, req)
	if err != nil {
		h.mgr.Release(userID, resolved)
		return nil, err
	}
	desk.Touch()

	sess := &PtySession{
		ID:         uuid.NewString(),
		UserID:     userID,
		DeviceID:   resolved,
		io:         io,
		outputDone: make(chan struct{}),
		onClose: func() {
			h.mgr.Release(userID, resolved)
		},
	}
	sess.onDetached = func(gen int) { h.reapAfterGrace(sess, gen) }
	h.mu.Lock()
	h.byID[sess.ID] = sess
	h.mu.Unlock()

	go h.pumpOutput(sess)
	sess.onDetached(0)
	return sess, nil
}

// reapAfterGrace 宽限期后若仍无连接且期间未重新附着（gen 未变），关闭该 PTY。
func (h *PtyHub) reapAfterGrace(sess *PtySession, gen int) {
	time.AfterFunc(ptyDetachGrace, func() {
		sess.mu.Lock()
		idle := !sess.closed && sess.attached == nil && sess.attachGen == gen
		sess.mu.Unlock()
		if idle {
			_ = h.Close(sess.ID, sess.UserID)
		}
	})
}

func (h *PtyHub) pumpOutput(sess *PtySession) {
	defer close(sess.outputDone)
	defer h.Close(sess.ID, sess.UserID)
	waitCh := make(chan error, 1)
	go func() {
		if sess.io != nil {
			waitCh <- sess.io.Wait()
		} else {
			waitCh <- nil
		}
	}()
	buf := make([]byte, 4096)
	for {
		if sess.io == nil {
			<-waitCh
			sess.markExit()
			return
		}
		n, err := sess.io.Read(buf)
		if n > 0 {
			sess.onOutput(buf[:n])
			if d := h.mgr.clientsPeek(sess.UserID, sess.DeviceID); d != nil {
				d.Touch()
			}
		}
		if err != nil {
			<-waitCh
			sess.markExit()
			return
		}
	}
}

// Get 按 id 取会话。
func (h *PtyHub) Get(id string) *PtySession {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.byID[strings.TrimSpace(id)]
}

// Close 结束会话；幂等。
func (h *PtyHub) Close(id, userID string) error {
	if h == nil {
		return nil
	}
	id = strings.TrimSpace(id)
	h.mu.Lock()
	sess := h.byID[id]
	if sess == nil {
		h.mu.Unlock()
		return nil
	}
	if userID != "" && sess.UserID != userID {
		h.mu.Unlock()
		return errors.New("无权关闭该 PTY")
	}
	delete(h.byID, id)
	h.mu.Unlock()
	sess.Kill()
	return nil
}

func (s *PtySession) onOutput(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	s.mu.Lock()
	conn := s.attached
	s.mu.Unlock()
	if conn == nil {
		return
	}
	s.writeMu.Lock()
	_ = conn.WriteMessage(websocket.BinaryMessage, chunk)
	s.writeMu.Unlock()
}

func (s *PtySession) markExit() {
	s.writeMu.Lock()
	conn := s.attached
	if conn != nil {
		_ = conn.WriteJSON(map[string]any{"type": "exit"})
	}
	s.writeMu.Unlock()
}

// Attach 将浏览器 WebSocket 挂到 PTY。
func (s *PtySession) Attach(conn *websocket.Conn) error {
	if s == nil || conn == nil {
		return errors.New("pty session not found")
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("pty session closed")
	}
	old := s.attached
	s.attachGen++
	gen := s.attachGen
	s.attached = conn
	s.mu.Unlock()
	if old != nil && old != conn {
		s.writeMu.Lock()
		_ = old.WriteJSON(map[string]any{"type": "error", "message": "会话已在其他连接附着"})
		s.writeMu.Unlock()
		_ = old.Close()
	}
	_ = conn.SetReadDeadline(time.Time{})
	for {
		messageType, payload, err := conn.ReadMessage()
		if err != nil {
			s.detach(conn, gen)
			return nil
		}
		s.mu.Lock()
		still := s.attached == conn && s.attachGen == gen && !s.closed
		io := s.io
		s.mu.Unlock()
		if !still {
			return nil
		}
		if messageType == websocket.BinaryMessage {
			if io != nil {
				if _, err := io.Write(payload); err != nil {
					return nil
				}
			}
			continue
		}
		if messageType == websocket.TextMessage {
			handlePtyControlIO(io, payload)
		}
	}
}

func (s *PtySession) detach(conn *websocket.Conn, gen int) {
	s.mu.Lock()
	detached := s.attached == conn && s.attachGen == gen
	if detached {
		s.attached = nil
	}
	s.mu.Unlock()
	if detached && s.onDetached != nil {
		s.onDetached(gen)
	}
}

// Kill 结束底层进程；幂等。
func (s *PtySession) Kill() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	io := s.io
	conn := s.attached
	s.attached = nil
	s.io = nil
	s.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
	if io != nil {
		_ = io.Close()
	}
	s.releaseOnce.Do(func() {
		if s.onClose != nil {
			s.onClose()
		}
	})
}

// Resize 调整 PTY 窗口。
func (s *PtySession) Resize(cols, rows int) {
	if s == nil {
		return
	}
	s.mu.Lock()
	io := s.io
	s.mu.Unlock()
	if io != nil {
		_ = io.Setsize(cols, rows)
	}
}

func handlePtyControlIO(io PtyIO, payload []byte) {
	if io == nil {
		return
	}
	var body struct {
		Type string `json:"type"`
		Cols int    `json:"cols"`
		Rows int    `json:"rows"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return
	}
	if body.Type != "resize" || body.Cols <= 0 || body.Rows <= 0 {
		return
	}
	_ = io.Setsize(body.Cols, body.Rows)
}

func sanitizeArgv(in []string) []string {
	out := make([]string, 0, len(in))
	for _, part := range in {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.ContainsRune(part, 0) {
			continue
		}
		out = append(out, part)
	}
	return out
}
