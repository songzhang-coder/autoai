package channel

import (
	"context"
	"strings"
	"time"

	"autoai/agent/internal/common/wsx"
)

// IsSessionTurnRunning 判断会话当前是否确有 turn 在执行。
func (m *Manager) IsSessionTurnRunning(sessionID string) bool {
	running, _, _, _, _ := m.SessionTurnRuntimeSnapshot(sessionID)
	if running {
		return true
	}
	return m.sessionHasActivePromptJob(sessionID)
}

// SessionTurnRuntimeSnapshot 返回会话「当前 turn」的精确运行态快照。
// running 为真表示确有一个 turn 正在进行（非「进程存活」），attach 时据此如实还原前端顶栏与阶段计时。
func (m *Manager) SessionTurnRuntimeSnapshot(sessionID string) (running bool, phase, toolName, turnID string, startedAt time.Time) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return false, "", "", "", time.Time{}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	st, ok := m.sessionRuntime[sessionID]
	if !ok {
		return false, "", "", "", time.Time{}
	}
	return true, st.Phase, st.ToolName, st.TurnID, st.Updated
}

// trackTurnRuntime 在事件分发收口（pushEnvelope）维护每会话「当前 turn」精确运行态。
// 仅跟踪主 run（runId 为空或 "main"）。同一阶段保留 Updated，并把 startedAt 写进信封供前端计时。
func (m *Manager) trackTurnRuntime(sessionID string, envelope wsx.Envelope) {
	if envelope.RunID != "" && envelope.RunID != "main" {
		return
	}
	switch envelope.Type {
	case "turn.progress":
		data, _ := envelope.Data.(map[string]any)
		phase := strings.TrimSpace(stringValue(data["phase"], ""))
		// 空 / idle / aborting 均表示当前 turn 不再处于活跃执行态。
		if phase == "" || phase == "idle" || phase == "aborting" {
			m.clearTurnRuntime(sessionID)
			return
		}
		toolName := strings.TrimSpace(stringValue(data["toolName"], ""))
		now := time.Now().UTC()
		startedAt := now
		m.mu.Lock()
		if m.sessionRuntime == nil {
			m.sessionRuntime = make(map[string]sessionTurnRuntime)
		}
		if prev, ok := m.sessionRuntime[sessionID]; ok &&
			prev.Phase == phase &&
			prev.ToolName == toolName &&
			!prev.Updated.IsZero() {
			startedAt = prev.Updated
		}
		m.sessionRuntime[sessionID] = sessionTurnRuntime{
			Phase:    phase,
			ToolName: toolName,
			TurnID:   envelope.TurnID,
			Updated:  startedAt,
		}
		m.mu.Unlock()
		if data != nil {
			data["startedAt"] = startedAt.Format(time.RFC3339Nano)
		}
	case "turn.terminal", "session.error":
		m.clearTurnRuntime(sessionID)
	}
}

func (m *Manager) clearTurnRuntime(sessionID string) {
	m.mu.Lock()
	delete(m.sessionRuntime, sessionID)
	_, pendingMode := m.pendingSessionMode[sessionID]
	if pendingMode {
		delete(m.pendingSessionMode, sessionID)
	}
	_, pendingPlan := m.pendingPlanExecute[sessionID]
	if pendingPlan {
		delete(m.pendingPlanExecute, sessionID)
	}
	m.mu.Unlock()
	// mode 权威在 DB；flag 只表示 idle 后要再推一次给活进程。
	if pendingMode || pendingPlan {
		m.applySessionMode(context.Background(), sessionID, m.cursorUserModeOf(sessionID))
	}
	if pendingPlan {
		m.enqueuePlanExecuteContinue(sessionID)
	}
}
