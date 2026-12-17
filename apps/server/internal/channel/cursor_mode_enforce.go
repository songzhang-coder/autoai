package channel

import (
	"context"
	"strings"
)

const wsAgentModeEnvKey = "WS_AGENT_MODE"

// rememberCursorUserMode 把用户选定模式写入 session_overrides.WS_AGENT_MODE。
// 业务逻辑：与前端 Composer 同源；Cursor ACP 会自动批准模型 SwitchMode，
// 拉回时只认这份落库权威，不做进程内旁路缓存。
func (m *Manager) rememberCursorUserMode(sessionID, modeID string) {
	sessionID = NormalizeSessionID(sessionID)
	modeID = normalizeCursorProductMode(modeID)
	if sessionID == "" || m == nil || m.store == nil {
		return
	}
	ownerUserID, err := m.store.ResolveSessionOwnerUser(context.Background(), sessionID)
	if err != nil || strings.TrimSpace(ownerUserID) == "" {
		return
	}
	env, err := m.store.GetSessionOverrideEnv(context.Background(), ownerUserID, sessionID)
	if err != nil || env == nil {
		env = map[string]string{}
	}
	env[wsAgentModeEnvKey] = modeID
	_ = m.store.UpsertSessionOverrideEnv(context.Background(), ownerUserID, sessionID, env)
}

// cursorUserModeOf 从 session_overrides.WS_AGENT_MODE 读用户选定模式；未设置视为 agent。
func (m *Manager) cursorUserModeOf(sessionID string) string {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" || m == nil || m.store == nil {
		return "agent"
	}
	ownerUserID, err := m.store.ResolveSessionOwnerUser(context.Background(), sessionID)
	if err != nil || strings.TrimSpace(ownerUserID) == "" {
		return "agent"
	}
	env, err := m.store.GetSessionOverrideEnv(context.Background(), ownerUserID, sessionID)
	if err != nil || env == nil {
		return "agent"
	}
	return normalizeCursorProductMode(env[wsAgentModeEnvKey])
}

// enforceCursorUserMode 若 Cursor 实际模式偏离用户选定，则排队/立即 set_mode 拉回。
// 业务逻辑：turn 进行中不可抢 ACP 读循环，只写 pendingSessionMode，idle 后由 clearTurnRuntime 补发。
func (m *Manager) enforceCursorUserMode(sessionID string) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" || m == nil {
		return
	}
	desired := m.cursorUserModeOf(sessionID)
	be := m.backendForSession(sessionID)
	if be == nil || !be.Alive() || be.Protocol() != backendProtocolCursor {
		return
	}
	if m.IsSessionTurnRunning(sessionID) {
		m.markPendingSessionMode(sessionID)
		return
	}
	m.applySessionMode(context.Background(), sessionID, desired)
}

// rejectCursorAgentModeDrift 处理 Cursor 上报的 current_mode_update。
// 业务逻辑：不向 UI 投影 Agent 自切模式；若与用户选定不一致则强制拉回。
func (m *Manager) rejectCursorAgentModeDrift(sessionID, reportedModeID string) {
	sessionID = NormalizeSessionID(sessionID)
	reported := normalizeCursorProductMode(reportedModeID)
	desired := m.cursorUserModeOf(sessionID)
	if sessionID == "" || reported == desired {
		return
	}
	m.enforceCursorUserMode(sessionID)
}

// normalizeCursorProductMode 归一化 Cursor/产品模式 id；空、code、plan、architect 一律视为 agent。
func normalizeCursorProductMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ask", "chat", "search":
		return "ask"
	default:
		return "agent"
	}
}
