package channel

import (
	"errors"
	"fmt"
	"strings"

	"autoai/agent/internal/agentloop/llm"
)

// rememberPromptAssistantTextLocked 累积本轮助手正文；与 turnStreams 解耦，供 CallStream 返回后 conclude。
// 调用方须已持 m.mu。
func (m *Manager) rememberPromptAssistantTextLocked(sessionID, full string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	if m.promptAssistantText == nil {
		m.promptAssistantText = map[string]string{}
	}
	m.promptAssistantText[sessionID] = full
}

func (m *Manager) peekPromptAssistantText(sessionID string) string {
	if m == nil {
		return ""
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.promptAssistantText == nil {
		return ""
	}
	return m.promptAssistantText[sessionID]
}

func (m *Manager) takePromptAssistantText(sessionID string) string {
	if m == nil {
		return ""
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.promptAssistantText == nil {
		return ""
	}
	text := m.promptAssistantText[sessionID]
	delete(m.promptAssistantText, sessionID)
	return text
}

func (m *Manager) clearPromptAssistantText(sessionID string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.promptAssistantText, sessionID)
}

// concludeCursorPrompt：CallStream 结束后唯一判定本轮结果。
// 用户取消优先；助手正文含 Cursor RetriableError 族 → ErrUnavailable；否则原样返回 callErr。
func (m *Manager) concludeCursorPrompt(sessionID string, callErr error) error {
	if isUserPromptCancel(callErr) {
		m.clearPromptAssistantText(sessionID)
		return callErr
	}
	text := m.takePromptAssistantText(sessionID)
	if note := unavailableNote(text); note != "" {
		return fmt.Errorf("%w: %s", llm.ErrUnavailable, note)
	}
	return callErr
}

func unavailableNote(text string) string {
	t := strings.ToLower(text)
	if strings.Contains(t, "retriableerror") ||
		strings.Contains(t, "http 503") ||
		strings.Contains(t, "[unavailable]") ||
		strings.Contains(t, "[aborted]") ||
		strings.Contains(t, "socket hang up") ||
		strings.Contains(t, "ping timed out") ||
		strings.Contains(t, "connection lost") ||
		strings.Contains(t, "econnreset") {
		return strings.TrimSpace(text)
	}
	return ""
}

func isUnavailableError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, llm.ErrUnavailable) {
		return true
	}
	return unavailableNote(err.Error()) != ""
}

// acpTerminalFromStop 用 stopReason + 本轮助手正文合成终态；RetriableError 族一律 failed。
func acpTerminalFromStop(stopReason, assistantText string, maxTurnsHit bool) (status, reason string) {
	if maxTurnsHit {
		return "failed", "max_turns"
	}
	if note := unavailableNote(assistantText); note != "" {
		return "failed", note
	}
	switch strings.TrimSpace(stopReason) {
	case "cancelled", "canceled":
		return "canceled", ""
	case "refusal", "error", "max_tokens":
		return "failed", ""
	default:
		return "resolved", ""
	}
}
