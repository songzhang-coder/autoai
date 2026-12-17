package channel

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"autoai/agent/internal/agentloop"
	"autoai/agent/internal/common/wsx"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/runner"

	"github.com/google/uuid"
)

const (
	compactReasonWake    = "wake_over_150k"
	compactReasonCommand = "command"
	compactAckText       = "Conversation compacted."
)

// compactCommandArgs 识别 /compact 或 command-name XML，返回自定义说明。
func compactCommandArgs(text string) (string, bool) {
	name, args, ok := agentloop.ParseSlashCommand(text)
	if !ok || !strings.EqualFold(name, "compact") {
		return "", false
	}
	return args, true
}

// CompressSessionContext 压缩模块入口：按会话策略压缩模型侧上下文。
// Cursor / AgentLoop 差异只在本模块内部适配，调用方不感知基座。
func (m *Manager) CompressSessionContext(ctx context.Context, user, sessionID string, used int) error {
	if m == nil {
		return nil
	}
	sessionID = NormalizeSessionID(sessionID)
	user = strings.TrimSpace(user)
	if sessionID == "" {
		return nil
	}
	policy := m.compactPolicy(ctx, user, sessionID)
	if used <= 0 {
		used = m.sessionContextUsed(sessionID)
	}
	limit := kernel.CompactRawMaxTokens(policy, 0)
	be := m.backendForSession(sessionID)
	if be == nil {
		if runner.LoadCursorACPSessionID(m.config.AgentsRoot, sessionID) != "" {
			return m.compactCursorACP(ctx, sessionID, user, "", true, used, limit, compactReasonWake)
		}
		return nil
	}
	switch be.Protocol() {
	case backendProtocolCursor:
		return m.compactCursorACP(ctx, sessionID, user, "", true, used, limit, compactReasonWake)
	case backendProtocolLoop:
		return m.compactLoopSession(ctx, sessionID, user, used, limit)
	default:
		return nil
	}
}

// compactPolicy 解析会话策略：本尊主会话为 bot，其余为 normal。
func (m *Manager) compactPolicy(ctx context.Context, user, sessionID string) kernel.CompactPolicy {
	if m == nil || m.store == nil {
		return kernel.CompactNormal
	}
	user = strings.TrimSpace(user)
	sessionID = NormalizeSessionID(sessionID)
	if user == "" || sessionID == "" {
		return kernel.CompactNormal
	}
	if _, err := m.store.GetBotBySession(ctx, user, sessionID); err == nil {
		return kernel.CompactBot
	}
	return kernel.CompactNormal
}

func (m *Manager) compactLoopSession(ctx context.Context, sessionID, userID string, used, limit int) error {
	be := m.loopBackend(sessionID)
	if be == nil || be.sess == nil {
		return nil
	}
	be.sess.SetCompactPolicy(m.compactPolicy(ctx, userID, sessionID))
	if err := be.sess.ForceCompactHard(ctx); err != nil {
		return err
	}
	after := be.sess.ContextUsedTokens()
	if after <= 0 {
		after = used
	}
	m.pushContextRotated(sessionID, userID, after, limit, compactReasonWake)
	return nil
}

func (m *Manager) compactCursorACP(ctx context.Context, sessionID, userID, custom string, isAuto bool, used, limit int, reason string) error {
	if used <= 0 {
		used = m.acpContextUsed(sessionID)
	}
	policy := m.compactPolicy(ctx, userID, sessionID)
	if policy == kernel.CompactBot {
		custom = kernel.MergeCompactCustom(custom, m.readDutyLedger(ctx, userID, sessionID))
	}
	summary := m.summarizeCursorACP(ctx, sessionID, userID, policy, custom)
	if policy == kernel.CompactBot {
		m.persistDutyLedger(ctx, userID, sessionID, summary)
	}
	note := kernel.CompactContinuationFor(policy, summary, isAuto)
	m.markCompactNote(sessionID, note)
	fromIndex := m.acpTranscriptIndex(sessionID)
	runner.ClearCursorACPSessionID(m.config.AgentsRoot, sessionID)
	m.closeRunner(sessionID, "compact")
	m.resetACPContextUsage(sessionID)
	m.pushCursorCompactCheckpoint(sessionID, userID, fromIndex, note)
	m.pushContextRotated(sessionID, userID, used, limit, reason)
	slog.Info("compact done",
		"sessionId", sessionID,
		"used", used,
		"limit", limit,
		"reason", reason,
		"summaryChars", len(strings.TrimSpace(summary)),
	)
	return nil
}

func (m *Manager) summarizeCursorACP(ctx context.Context, sessionID, userID string, policy kernel.CompactPolicy, custom string) string {
	be := m.cursorBackend(sessionID)
	if be == nil || !be.Alive() || be.proc == nil {
		return ""
	}
	payload, err := json.Marshal(map[string]any{"text": kernel.CompactPromptFor(policy, custom)})
	if err != nil {
		return ""
	}
	promptCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var text strings.Builder
	_, _ = be.proc.CallStream(promptCtx, runner.Request{
		Type:       "prompt",
		SessionID:  sessionID,
		AgentsRoot: m.config.AgentsRoot,
		Payload:    payload,
	}, func(event runner.Event) error {
		if event.Type != "acp.update" {
			return nil
		}
		update, _ := event.Data["update"].(map[string]any)
		if update == nil {
			return nil
		}
		switch stringValue(update["sessionUpdate"], "") {
		case "agent_message_chunk":
			chunk := contentBlockText(update["content"])
			text.WriteString(chunk)
			m.addACPUsageText(sessionID, chunk, true)
		case "tool_call":
			slog.Info("cursor compact cancel tools", "sessionId", sessionID, "userId", userID)
			cancel()
			if be.Alive() {
				_ = be.proc.Notify("session/cancel", map[string]any{})
			}
		}
		return nil
	})
	return text.String()
}

func (m *Manager) markCompactNote(sessionID, note string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	note = strings.TrimSpace(note)
	if sessionID == "" || note == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.compactNotes == nil {
		m.compactNotes = map[string]string{}
	}
	m.compactNotes[sessionID] = note
}

func (m *Manager) takeCompactNote(sessionID string) string {
	if m == nil {
		return ""
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return ""
	}
	m.mu.Lock()
	note := m.compactNotes[sessionID]
	delete(m.compactNotes, sessionID)
	m.mu.Unlock()
	return note
}

func (m *Manager) sessionContextUsed(sessionID string) int {
	if used := m.acpContextUsed(sessionID); used > 0 {
		return used
	}
	if be := m.loopBackend(sessionID); be != nil && be.sess != nil {
		return be.sess.ContextUsedTokens()
	}
	return 0
}

func (m *Manager) acpTranscriptIndex(sessionID string) int {
	if m == nil {
		return 0
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.acpNextIndex == nil {
		return 0
	}
	return m.acpNextIndex[sessionID]
}

func (m *Manager) pushCursorCompactCheckpoint(sessionID, userID string, fromIndex int, note string) {
	messages := []any{}
	if strings.TrimSpace(note) != "" {
		messages = append(messages, acpUserPromptMessage(note))
	}
	env := wsx.Envelope{
		ProtocolVersion: wsx.ProtocolVersion,
		EventID:         uuid.NewString(),
		SessionID:       sessionID,
		RunID:           "main",
		Seq:             m.nextSeq(sessionID),
		Timestamp:       time.Now().UTC(),
		OwnerUserID:     userID,
		Kind:            "snapshot",
		Type:            agentloop.ContextCheckpointEvent,
		Data: map[string]any{
			"fromIndex": fromIndex,
			"messages":  messages,
		},
	}
	_ = m.persistSessionEnvelope(context.Background(), env)
}

func (m *Manager) pushContextRotated(sessionID, userID string, used, limit int, reason string) {
	if limit <= 0 {
		limit = kernel.BotCompactTokens
	}
	_ = m.pushEnvelope(sessionID, wsx.Envelope{
		ProtocolVersion: wsx.ProtocolVersion,
		EventID:         uuid.NewString(),
		SessionID:       sessionID,
		RunID:           "main",
		Seq:             m.nextSeq(sessionID),
		Timestamp:       time.Now().UTC(),
		OwnerUserID:     userID,
		Kind:            "snapshot",
		Type:            "context.rotated",
		Data: map[string]any{
			"used":   used,
			"limit":  limit,
			"reason": reason,
		},
	})
	meta := map[string]any{}
	if usage := m.acpSessionUsageSnapshot(sessionID); usage != nil {
		meta["sessionUsage"] = usage
	}
	if contextUsage := m.acpContextUsagePayload(sessionID); contextUsage != nil {
		meta["contextUsage"] = contextUsage
	} else {
		meta["contextUsage"] = map[string]any{
			"totalTokens":  0,
			"rawMaxTokens": limit,
			"percentage":   0,
		}
	}
	_ = m.pushEnvelope(sessionID, wsx.NewSnapshot(sessionID, userID, "session.snapshot", meta))
}

func (m *Manager) pushACPCompactAck(sessionID, userID string) {
	first, index, itemID, full := m.beginOrUpdateACPAssistant(sessionID, compactAckText)
	msg := acpTranscriptMessage("assistant", full)
	data := map[string]any{
		"itemId": itemID, "index": index, "itemKind": "assistant", "message": msg,
	}
	if first {
		_ = m.pushEnvelope(sessionID, m.itemEmitBase(sessionID, userID, "", "main", "delta", TypeItemStarted, data))
	}
	_ = m.pushEnvelope(sessionID, m.itemEmitBase(sessionID, userID, "", "main", "delta", TypeItemCompleted, data))
	m.closeACPAssistantText(sessionID)
}
