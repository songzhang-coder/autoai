package channel

import (
	"context"
	"errors"
	"strings"

	"autoai/agent/internal/kernel"
)

// LiveStarter 打开这条会话绑定桌面上的实时活会话。
type LiveStarter interface {
	Start(ctx context.Context, userID, sessionID, deviceID, text string) error
	Running(sessionID string) bool
}

// SetLiveStarter 组装期注入。
func (m *Manager) SetLiveStarter(s LiveStarter) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.live = s
	m.mu.Unlock()
}

func (m *Manager) liveRunning(sessionID string) bool {
	if m == nil {
		return false
	}
	m.mu.RLock()
	s := m.live
	m.mu.RUnlock()
	return s != nil && s.Running(sessionID)
}

// queueLive 快机回合先记下任务，等本轮放开实时连接后再打开活会话。
func (m *Manager) queueLive(sessionID, text string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	text = strings.TrimSpace(text)
	m.mu.Lock()
	if m.pendingLive == nil {
		m.pendingLive = map[string]string{}
	}
	m.pendingLive[sessionID] = text
	m.mu.Unlock()
}

func (m *Manager) takeLive(sessionID string) (string, bool) {
	if m == nil {
		return "", false
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	text := strings.TrimSpace(m.pendingLive[sessionID])
	delete(m.pendingLive, sessionID)
	m.mu.Unlock()
	return text, text != ""
}

// startBoundLive 用会话绑定的工作环境打开实时活会话。
func (m *Manager) startBoundLive(ctx context.Context, userID, sessionID, text string) error {
	if m == nil {
		return errors.New("live unavailable")
	}
	m.mu.RLock()
	starter := m.live
	m.mu.RUnlock()
	if starter == nil {
		return errors.New("live unavailable")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("live task is required")
	}
	env, err := m.sessionOverrideEnv(ctx, userID, sessionID)
	if err != nil {
		return err
	}
	deviceID := strings.TrimSpace(env[kernel.KeyTerminal])
	if deviceID == "" {
		return errors.New("bound desktop required")
	}
	return starter.Start(ctx, userID, sessionID, deviceID, text)
}
