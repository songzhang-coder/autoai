package channel

import (
	"strings"

	"autoai/agent/internal/common/app"
)

func ensureListenSet(conn *channelConnection) {
	if conn == nil {
		return
	}
	if conn.listens == nil {
		conn.listens = map[string]struct{}{}
	}
}

// FocusChannelSession：这条连接此后只收这一个 session。
func (m *Manager) FocusChannelSession(sessionID, connectionID string) {
	if m == nil {
		return
	}
	sid := NormalizeSessionID(sessionID)
	connID := strings.TrimSpace(connectionID)
	if sid == "" || connID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	conn := m.channelConns[connID]
	if conn == nil {
		return
	}
	conn.sessionID = sid
	conn.listenAll = false
	conn.listens = map[string]struct{}{sid: {}}
}

// ListenChannelSession：订阅该 session；sessionID 为 * 时收该用户全部会话。
func (m *Manager) ListenChannelSession(sessionID, connectionID string) {
	if m == nil {
		return
	}
	connID := strings.TrimSpace(connectionID)
	if connID == "" {
		return
	}
	if strings.TrimSpace(sessionID) == app.ChannelListenAll {
		m.mu.Lock()
		defer m.mu.Unlock()
		conn := m.channelConns[connID]
		if conn == nil {
			return
		}
		conn.listenAll = true
		return
	}
	sid := NormalizeSessionID(sessionID)
	if sid == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	conn := m.channelConns[connID]
	if conn == nil {
		return
	}
	ensureListenSet(conn)
	conn.listens[sid] = struct{}{}
	if NormalizeSessionID(conn.sessionID) == "" {
		conn.sessionID = sid
	}
}

// UnlistenChannelSession：取消订阅；sessionID 为 * 时取消全量订阅。
func (m *Manager) UnlistenChannelSession(sessionID, connectionID string) {
	if m == nil {
		return
	}
	connID := strings.TrimSpace(connectionID)
	if connID == "" {
		return
	}
	if strings.TrimSpace(sessionID) == app.ChannelListenAll {
		m.mu.Lock()
		defer m.mu.Unlock()
		conn := m.channelConns[connID]
		if conn == nil {
			return
		}
		conn.listenAll = false
		return
	}
	sid := NormalizeSessionID(sessionID)
	if sid == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	conn := m.channelConns[connID]
	if conn == nil {
		return
	}
	ensureListenSet(conn)
	delete(conn.listens, sid)
	if NormalizeSessionID(conn.sessionID) == sid {
		conn.sessionID = ""
		for next := range conn.listens {
			conn.sessionID = next
			break
		}
	}
}

func connReceivesSession(conn *channelConnection, sessionID, userID string) bool {
	if conn == nil {
		return false
	}
	if strings.TrimSpace(conn.userID) != strings.TrimSpace(userID) {
		return false
	}
	sid := NormalizeSessionID(sessionID)
	if sid == "" {
		return false
	}
	if conn.listenAll {
		return true
	}
	if conn.listens != nil {
		_, ok := conn.listens[sid]
		return ok
	}
	return NormalizeSessionID(conn.sessionID) == sid
}
