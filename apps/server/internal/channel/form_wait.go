package channel

import (
	"context"
	"log/slog"
	"strings"
)

// endTurnAwaitingUser 结束会话当前这一轮：AgentLoop 在本批工具结果写入后收口；Cursor 软取消本轮，终态记为 resolved。
// session.sleep 成功后必须停轮，CommitSleep 才能写入闹钟与唤醒词。
func (m *Manager) endTurnAwaitingUser(sessionID, reason string) {
	reason = strings.TrimSpace(reason)
	slog.Info("ends turn", "sessionId", sessionID, "reason", reason)
	if be := m.backendForSession(sessionID); be != nil && be.EndTurnAwaitingUser() {
		return
	}
	if !m.hasActivePrompt(sessionID) {
		return
	}
	m.mu.Lock()
	if m.askEndedTurn == nil {
		m.askEndedTurn = map[string]bool{}
	}
	m.askEndedTurn[sessionID] = true
	m.mu.Unlock()
	cancelReason := reason
	if cancelReason == "" {
		cancelReason = "end_turn"
	}
	m.cancelActivePrompt(sessionID, cancelReason)
}

// takeAskEndedTurn 取走「本轮已主动收口」标记（session.sleep）。
func (m *Manager) takeAskEndedTurn(sessionID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	ended := m.askEndedTurn[sessionID]
	delete(m.askEndedTurn, sessionID)
	return ended
}

// peekAskEndedTurn 本轮是否已因 sleep 标记收口（不取走）。
func (m *Manager) peekAskEndedTurn(sessionID string) bool {
	if m == nil {
		return false
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.askEndedTurn[sessionID]
}

// clearAskEndedTurn 用户纠正打断 sleep 收口标记。
func (m *Manager) clearAskEndedTurn(sessionID string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	delete(m.askEndedTurn, sessionID)
	m.mu.Unlock()
}

// noteSteerAccepted 记录已写入 Cursor 的纠正；若随后被 sleep 掐死且模型未接手，收口后重开一轮。
func (m *Manager) noteSteerAccepted(sessionID, text string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	text = strings.TrimSpace(text)
	if sessionID == "" || text == "" {
		return
	}
	m.clearAskEndedTurn(sessionID)
	if m.life != nil {
		m.life.ClearStagedSleep(sessionID)
	}
	m.mu.Lock()
	ts := m.turnState(sessionID)
	ts.SteerReplayText = text
	ts.SteerSeenModel = false
	m.mu.Unlock()
}

// markSteerSeenModel Steer 之后模型已开口或新开工具。
func (m *Manager) markSteerSeenModel(sessionID string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := m.turnStreams[sessionID]
	if ts == nil || strings.TrimSpace(ts.SteerReplayText) == "" {
		return
	}
	ts.SteerSeenModel = true
}

// takeUnconsumedSteer 取走「Steer 已写入但模型未接手」的纠正正文，供收口后重开一轮。
func (m *Manager) takeUnconsumedSteer(sessionID string) string {
	if m == nil {
		return ""
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := m.turnStreams[sessionID]
	if ts == nil {
		return ""
	}
	text := strings.TrimSpace(ts.SteerReplayText)
	seen := ts.SteerSeenModel
	ts.SteerReplayText = ""
	ts.SteerSeenModel = false
	if text == "" || seen {
		return ""
	}
	return text
}

// replayUnconsumedSteer 把被 sleep/取消吞掉的 Steer 开成新一轮（用户气泡已在首次 Steer 写入）。
func (m *Manager) replayUnconsumedSteer(sessionID, userID string) {
	text := m.takeUnconsumedSteer(sessionID)
	if text == "" {
		return
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		if sess, ok := m.sessionInfo(sessionID); ok {
			userID = sess.UserID
		}
	}
	channel := m.sessionChannel(sessionID)
	slog.Info("replay steer after sleep cancel", "sessionId", sessionID, "chars", len(text))
	go func() {
		_, err := m.startPromptWhenIdle(context.Background(), PromptItem{
			UserID:      userID,
			SessionID:   sessionID,
			ChannelType: channel,
			Text:        text,
			Meta:        map[string]any{"steer_replay": true},
		})
		if err != nil {
			slog.Warn("replay steer enqueue", "sessionId", sessionID, "err", err)
		}
	}()
}
