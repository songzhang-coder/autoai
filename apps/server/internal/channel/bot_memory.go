package channel

import (
	"context"
	"strings"
	"time"

	"autoai/agent/internal/kernel"
)

func (m *Manager) sessionBotID(user, sessionID string) string {
	if m == nil || m.store == nil {
		return ""
	}
	botID, err := m.store.SessionBotID(context.Background(), user, sessionID)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(botID)
}

func (m *Manager) pushAccountMemory(ctx context.Context, user, sessionID string) string {
	botID := m.sessionBotID(user, sessionID)
	if botID == "" {
		return ""
	}
	desk := m.hostExecTarget(sessionID).desk
	if desk == nil {
		return ""
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
	}
	rel := kernel.MemoryRel(botID)
	if rel == "" {
		return ""
	}
	if _, err := desk.Stat(ctx, rel); err != nil {
		_ = desk.Write(ctx, rel, []byte(kernel.MemoryTemplate))
	}
	raw, info, err := desk.Read(ctx, rel)
	if err != nil || info.IsDir {
		return ""
	}
	// Cursor：L1 已进 .cursor/rules；逐轮只投 L2 台账 + L3 索引。
	body, _ := kernel.RenderMemoryCursorPrompt(kernel.SplitMemory(string(raw)))
	return body
}

func (m *Manager) readDutyLedger(ctx context.Context, user, sessionID string) string {
	botID := m.sessionBotID(user, sessionID)
	if botID == "" {
		return ""
	}
	desk := m.hostExecTarget(sessionID).desk
	if desk == nil {
		return ""
	}
	rel := kernel.MemoryRel(botID)
	if rel == "" {
		return ""
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
	}
	raw, info, err := desk.Read(ctx, rel)
	if err != nil || info.IsDir {
		return ""
	}
	return kernel.MemorySectionBody(string(raw), kernel.DutyLedgerTitle)
}

func (m *Manager) persistDutyLedger(ctx context.Context, user, sessionID, summary string) {
	ledger := kernel.ExtractDutyLedger(summary)
	if ledger == "" {
		return
	}
	botID := m.sessionBotID(user, sessionID)
	if botID == "" {
		return
	}
	desk := m.hostExecTarget(sessionID).desk
	if desk == nil {
		return
	}
	rel := kernel.MemoryRel(botID)
	if rel == "" {
		return
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
	}
	if _, err := desk.Stat(ctx, rel); err != nil {
		_ = desk.Write(ctx, rel, []byte(kernel.MemoryTemplate))
	}
	raw, info, err := desk.Read(ctx, rel)
	body := ""
	if err == nil && !info.IsDir {
		body = string(raw)
	}
	next := kernel.UpsertMemorySection(body, kernel.DutyLedgerTitle, ledger)
	if next == "" || next == body {
		return
	}
	_ = desk.Write(ctx, rel, []byte(next))
}
