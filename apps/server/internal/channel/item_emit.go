package channel

import (
	"time"

	"autoai/agent/internal/agentloop/stream"
	"autoai/agent/internal/common/wsx"

	"github.com/google/uuid"
)

// itemEmitBase 构造一条 item 信封的公共字段。
func (m *Manager) itemEmitBase(sessionID, userID, turnID, runID, kind, typ string, data map[string]any) wsx.Envelope {
	if runID == "" {
		runID = "main"
	}
	return wsx.Envelope{
		ProtocolVersion: wsx.ProtocolVersion,
		EventID:         uuid.NewString(),
		SessionID:       sessionID,
		TurnID:          turnID,
		RunID:           runID,
		Seq:             m.nextSeq(sessionID),
		Timestamp:       time.Now().UTC(),
		OwnerUserID:     userID,
		AgentName:       userID,
		Kind:            kind,
		Type:            typ,
		Data:            data,
	}
}

// emitItemStarted 开槽并落库。
func (m *Manager) emitItemStarted(sessionID, userID, turnID, runID, itemID string, index int, itemKind string, message any) error {
	data := map[string]any{
		"itemId":   itemID,
		"index":    index,
		"itemKind": itemKind,
	}
	if message != nil {
		data["message"] = message
	}
	return m.pushEnvelope(sessionID, m.itemEmitBase(sessionID, userID, turnID, runID, "delta", TypeItemStarted, data))
}

// emitItemDelta 直播累计正文，不落库。
func (m *Manager) emitItemDelta(sessionID, userID, turnID, runID, itemID string, index int, text string) error {
	return m.pushEnvelope(sessionID, m.itemEmitBase(sessionID, userID, turnID, runID, "delta", TypeItemDelta, map[string]any{
		"itemId": itemID,
		"index":  index,
		"text":   text,
	}))
}

// emitItemCompleted 权威终态，落库。
func (m *Manager) emitItemCompleted(sessionID, userID, turnID, runID, itemID string, index int, itemKind string, message any) error {
	return m.pushEnvelope(sessionID, m.itemEmitBase(sessionID, userID, turnID, runID, "delta", TypeItemCompleted, map[string]any{
		"itemId":   itemID,
		"index":    index,
		"itemKind": itemKind,
		"message":  message,
	}))
}

// emitItemRemoved 撤回。
func (m *Manager) emitItemRemoved(sessionID, userID, turnID, runID string, index int) error {
	return m.pushEnvelope(sessionID, m.itemEmitBase(sessionID, userID, turnID, runID, "delta", TypeItemRemoved, map[string]any{
		"index": index,
	}))
}

// acpAssistantShouldPush 按 Coalescer 决定本片是否立刻推 item.delta。
func (m *Manager) acpAssistantShouldPush(sessionID, chunk string, first bool) bool {
	if m == nil {
		return true
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.turnState(sessionID)
	if st.TextCoalescer == nil {
		st.TextCoalescer = stream.NewCoalescer()
	}
	return st.TextCoalescer.Add(chunk, first)
}

// acpAssistantItemID 当前助手气泡的稳定 itemId（按 slot 生成一次）。
func (m *Manager) acpAssistantItemIDLocked(sessionID string) string {
	st := m.turnState(sessionID)
	if st.AssistantItemID == "" {
		st.AssistantItemID = uuid.NewString()
	}
	return st.AssistantItemID
}
