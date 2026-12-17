package channel

import (
	"context"
	"errors"
	"strings"
	"time"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/wsx"

	"github.com/google/uuid"
)

// channelConnection 一条已登记的通道：web 与插件 listen 同形。
type channelConnection struct {
	id        string
	userID    string
	channel   string
	sessionID string
	listens   map[string]struct{}
	listenAll bool
	push      func(wsx.Envelope) error
}

// RegisterChannelConnection 登记一条通道。空 listen 不收会话信封；ListenAll 收该用户全部会话。
func (m *Manager) RegisterChannelConnection(_ context.Context, req app.ChannelConnectionRequest) (string, error) {
	if m == nil {
		return "", errors.New("channel hub is not ready")
	}
	userID := strings.TrimSpace(req.UserID)
	if userID == "" {
		return "", errors.New("userId is required")
	}
	if req.Push == nil {
		return "", errors.New("channel push is required")
	}
	channel := strings.TrimSpace(req.Channel)
	if channel == "" {
		channel = app.ChannelWeb
	}
	id := uuid.NewString()
	m.mu.Lock()
	if m.channelConns == nil {
		m.channelConns = map[string]*channelConnection{}
	}
	m.channelConns[id] = &channelConnection{
		id:        id,
		userID:    userID,
		channel:   channel,
		listens:   map[string]struct{}{},
		listenAll: req.ListenAll,
		push:      req.Push,
	}
	m.mu.Unlock()
	return id, nil
}

// UnregisterChannelConnection 去掉一条通道连接。
func (m *Manager) UnregisterChannelConnection(_ context.Context, id string) error {
	if m == nil {
		return nil
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	m.mu.Lock()
	delete(m.channelConns, id)
	m.mu.Unlock()
	return nil
}

func (m *Manager) sessionConnections(sessionID, userID string) []*channelConnection {
	if m == nil {
		return nil
	}
	userID = strings.TrimSpace(userID)
	sessionID = NormalizeSessionID(sessionID)
	if userID == "" || sessionID == "" {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	conns := make([]*channelConnection, 0, len(m.channelConns))
	for _, conn := range m.channelConns {
		if conn == nil || conn.push == nil {
			continue
		}
		if !connReceivesSession(conn, sessionID, userID) {
			continue
		}
		conns = append(conns, conn)
	}
	return conns
}

func (m *Manager) userConnections(userID string) []*channelConnection {
	if m == nil {
		return nil
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	conns := make([]*channelConnection, 0, len(m.channelConns))
	for _, conn := range m.channelConns {
		if conn != nil && conn.push != nil && strings.TrimSpace(conn.userID) == userID {
			conns = append(conns, conn)
		}
	}
	return conns
}

func (m *Manager) pushToConnections(conns []*channelConnection, envelope wsx.Envelope) error {
	var firstErr error
	for _, conn := range conns {
		if conn == nil || conn.push == nil {
			continue
		}
		step := time.Now()
		err := conn.push(envelope)
		notePushSlow("ws_write", time.Since(step), envelope,
			"connId", conn.id,
			"channel", conn.channel,
			"listenAll", conn.listenAll,
			"err", errString(err),
		)
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
