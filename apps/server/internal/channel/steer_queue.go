package channel

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"autoai/agent/internal/agentloop"
)

// steerQueued 一轮进行中、Steer 尚未就绪时暂存的用户开口。
type steerQueued struct {
	UserID      string
	ChannelType string
	Text        string
}

// enqueueSteer 把空 Beat 入站排进 Steer 队列，并拉起泵。
func (m *Manager) enqueueSteer(sessionID, userID, channelType, text string) {
	sessionID = NormalizeSessionID(sessionID)
	text = strings.TrimSpace(text)
	userID = strings.TrimSpace(userID)
	channelType = strings.TrimSpace(channelType)
	if m == nil || sessionID == "" || userID == "" || channelType == "" || text == "" {
		return
	}
	m.mu.Lock()
	if m.pendingSteers == nil {
		m.pendingSteers = map[string][]steerQueued{}
	}
	m.pendingSteers[sessionID] = append(m.pendingSteers[sessionID], steerQueued{
		UserID:      userID,
		ChannelType: channelType,
		Text:        text,
	})
	m.mu.Unlock()
	m.kickSteerPump(sessionID)
}

// kickSteerPump 保证每会话最多一个泵在跑。
func (m *Manager) kickSteerPump(sessionID string) {
	sessionID = NormalizeSessionID(sessionID)
	if m == nil || sessionID == "" {
		return
	}
	m.mu.Lock()
	if m.steerPumping == nil {
		m.steerPumping = map[string]bool{}
	}
	if m.steerPumping[sessionID] {
		m.mu.Unlock()
		return
	}
	m.steerPumping[sessionID] = true
	m.mu.Unlock()
	go m.pumpSteerQueue(sessionID)
}

func (m *Manager) pumpSteerQueue(sessionID string) {
	defer func() {
		m.mu.Lock()
		delete(m.steerPumping, sessionID)
		left := len(m.pendingSteers[sessionID])
		m.mu.Unlock()
		if left > 0 {
			m.kickSteerPump(sessionID)
		}
	}()
	for {
		item, ok := m.peekSteer(sessionID)
		if !ok {
			return
		}
		if !m.sessionHasActivePromptJob(sessionID) {
			m.flushSteerAsPrompts(sessionID)
			return
		}
		be := m.backendForSession(sessionID)
		if be == nil {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		err := be.Steer(item.Text)
		if err == nil {
			m.popSteer(sessionID)
			continue
		}
		if !errors.Is(err, agentloop.ErrSteerInactive) {
			slog.Warn("steer queue", "sessionId", sessionID, "err", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (m *Manager) peekSteer(sessionID string) (steerQueued, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rows := m.pendingSteers[sessionID]
	if len(rows) == 0 {
		return steerQueued{}, false
	}
	return rows[0], true
}

func (m *Manager) popSteer(sessionID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rows := m.pendingSteers[sessionID]
	if len(rows) == 0 {
		return
	}
	m.pendingSteers[sessionID] = append([]steerQueued{}, rows[1:]...)
	if len(m.pendingSteers[sessionID]) == 0 {
		delete(m.pendingSteers, sessionID)
	}
}

func (m *Manager) takeAllSteers(sessionID string) []steerQueued {
	m.mu.Lock()
	defer m.mu.Unlock()
	rows := m.pendingSteers[sessionID]
	delete(m.pendingSteers, sessionID)
	return rows
}

// flushSteerAsPrompts 当前轮已结束：队列里的开口改开新轮，避免丢失。
func (m *Manager) flushSteerAsPrompts(sessionID string) {
	for _, item := range m.takeAllSteers(sessionID) {
		_, err := m.startPromptWhenIdle(context.Background(), PromptItem{
			UserID:      item.UserID,
			SessionID:   sessionID,
			ChannelType: item.ChannelType,
			Text:        item.Text,
		})
		if err != nil {
			slog.Warn("steer queue flush", "sessionId", sessionID, "err", err)
		}
	}
}

func (m *Manager) pendingSteerCount(sessionID string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.pendingSteers[sessionID])
}
