package channel

import (
	"strings"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/wsx"
)

// NotifyBrowserSessionMeta 向已附着会话的浏览器通道推一条 session.meta（不经 runner）。
func (m *Manager) NotifyBrowserSessionMeta(sessionID string, data map[string]any) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	session, ok := m.sessionInfo(sessionID)
	if !ok {
		return
	}
	payload := map[string]any{}
	for k, v := range data {
		payload[k] = v
	}
	_ = m.pushEnvelope(sessionID, wsx.NewSnapshot(sessionID, session.UserID, "session.snapshot", payload))
}

// BroadcastEnvChanged 向会话属主的全部浏览器连接广播 session.env.changed。
// changed 为会话环境视图（密钥为引用）本次变更的 key→新值（空串表示清空）；仅推在线浏览器，不落库。
// 会话可能尚未附着 runner、连接也可能未 listen（新建会话在底栏选字段），按属主投递保证底栏总能收到。
func (m *Manager) BroadcastEnvChanged(sessionID, userID string, changed map[string]string) {
	sessionID = NormalizeSessionID(sessionID)
	userID = strings.TrimSpace(userID)
	if sessionID == "" || userID == "" || len(changed) == 0 {
		return
	}
	envelope := wsx.NewRunnerEvent(sessionID, userID, "session.env.changed", map[string]any{"env": changed})
	_ = m.pushToConnections(m.userConnections(userID), envelope)
	m.kickBotRuntimeSync(userID, sessionID, botRuntimeNeedsFullSync(changed), changed)
}

// BroadcastUserEvent 向该用户全部通道连接推送用户级事件（不依赖 session listen）。
func (m *Manager) BroadcastUserEvent(userID, eventType string, data map[string]any) {
	userID = strings.TrimSpace(userID)
	eventType = strings.TrimSpace(eventType)
	if userID == "" || eventType == "" {
		return
	}
	if data == nil {
		data = map[string]any{}
	}
	envelope := wsx.NewRunnerEvent("", userID, eventType, data)
	_ = m.pushToConnections(m.userConnections(userID), envelope)
}

func (m *Manager) rememberChannel(sessionID, channel string) {
	sessionID = NormalizeSessionID(sessionID)
	channel = strings.TrimSpace(channel)
	if m == nil || sessionID == "" || channel == "" {
		return
	}
	m.mu.Lock()
	if m.lastPromptChannel == nil {
		m.lastPromptChannel = map[string]string{}
	}
	m.lastPromptChannel[sessionID] = channel
	m.mu.Unlock()
}

func (m *Manager) sessionChannel(sessionID string) string {
	sessionID = NormalizeSessionID(sessionID)
	if m == nil || sessionID == "" {
		return app.ChannelWeb
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if ch := strings.TrimSpace(m.lastPromptChannel[sessionID]); ch != "" {
		return ch
	}
	return app.ChannelWeb
}
