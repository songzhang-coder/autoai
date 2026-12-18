package channel

import (
	"context"
	"strings"
	"time"

	agentlooptools "autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/common/wsx"

	"github.com/google/uuid"
)

// stopSessionTurn 停止=硬杀收口：取消 turn、拆 CDP/权限死等、关后端、清 prompt 门闩。
func (m *Manager) stopSessionTurn(sessionID, userID, reason, queueError string) {
	if reason != "shutdown" {
		m.bumpUserStop(sessionID)
		m.dropPendingPlanExecute(sessionID)
	}
	m.cancelActivePrompt(sessionID, reason)
	if be := m.backendForSession(sessionID); be != nil {
		be.AbortHard()
		be.Close(reason)
	} else {
		agentlooptools.BrowserOnSessionDetach(sessionID)
	}
	m.clearPromptJobForSession(sessionID, queueError)
	m.clearTurnRuntime(sessionID)
	m.clearResumeAttempts(sessionID)
	if reason != "shutdown" {
		m.markSessionIdle(sessionID, "")
	}
	_ = m.pushEnvelope(sessionID, wsx.Envelope{
		ProtocolVersion: wsx.ProtocolVersion,
		EventID:         uuid.NewString(),
		SessionID:       sessionID,
		RunID:           "main",
		Seq:             m.nextSeq(sessionID),
		Timestamp:       time.Now().UTC(),
		OwnerUserID:     userID,
		Kind:            "delta",
		Type:            "turn.progress",
		Data:            map[string]any{"phase": "idle"},
	})
}

// markPendingSessionMode 标记 idle 后需按 DB 中的 WS_AGENT_MODE 补发 set_mode。
func (m *Manager) markPendingSessionMode(sessionID string) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" || m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pendingSessionMode == nil {
		m.pendingSessionMode = make(map[string]struct{})
	}
	m.pendingSessionMode[sessionID] = struct{}{}
}

// dropPendingPlanExecute 用户停止时丢掉待续跑的计划实现，本回合只收口。
func (m *Manager) dropPendingPlanExecute(sessionID string) {
	sessionID = NormalizeSessionID(sessionID)
	if m == nil || sessionID == "" {
		return
	}
	m.mu.Lock()
	delete(m.pendingPlanExecute, sessionID)
	m.mu.Unlock()
}

// markPendingPlanExecute 标记 Build 批准后需在 idle 续跑实现。
func (m *Manager) markPendingPlanExecute(sessionID string) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" || m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pendingPlanExecute == nil {
		m.pendingPlanExecute = make(map[string]struct{})
	}
	m.pendingPlanExecute[sessionID] = struct{}{}
}

// hasActivePrompt 判断会话是否仍有未返回的 CallStream（比 sessionRuntime 更贴近进程生命周期）。
func (m *Manager) hasActivePrompt(sessionID string) bool {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" || m == nil {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.promptCancels[sessionID] != nil
}

// enqueuePlanExecuteContinue 在 Build 批准的 turn 收口后补一句「按计划实现」，避免 plan 模式直接 end_turn。
func (m *Manager) enqueuePlanExecuteContinue(sessionID string) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" || m == nil {
		return
	}
	session, ok := m.sessionInfo(sessionID)
	if !ok {
		return
	}
	_, err := m.startPromptItem(context.Background(), PromptItem{
		UserID:      session.UserID,
		SessionID:   sessionID,
		ChannelType: m.sessionChannel(sessionID),
		Text:        "计划已批准。请立即按已批准计划开始编码实现，不要再进入 Plan 模式。",
		Meta: map[string]any{
			"ingress_source":    "plan_execute",
			"plan_execute":      true,
			"workspace_user_id": session.UserID,
		},
	})
	if err != nil {
		return
	}
}

// applySessionMode 向 Cursor 活进程非阻塞推送 session/set_mode；失败不阻断（下次握手再读 WS_AGENT_MODE）。
func (m *Manager) applySessionMode(ctx context.Context, sessionID, modeID string) {
	sessionID = NormalizeSessionID(sessionID)
	modeID = strings.TrimSpace(modeID)
	if sessionID == "" || modeID == "" {
		return
	}
	be := m.backendForSession(sessionID)
	if be == nil || !be.Alive() || be.Protocol() != backendProtocolCursor {
		return
	}
	_ = be.SetSessionMode(ctx, modeID)
}
