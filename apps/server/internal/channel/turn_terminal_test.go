package channel

import (
	"fmt"
	"testing"
)

// TestNormalizeTurnTerminalEmptyResolved 无正文、无 delta 的 resolved 收口为 failed/empty_output，保留用量与定时触发。
func TestNormalizeTurnTerminalEmptyResolved(t *testing.T) {
	m := &Manager{}
	got := m.normalizeTurnTerminal("s1", map[string]any{
		"status":           "resolved",
		"sessionUsage":     map[string]any{"inputTokens": 1},
		"scheduledTrigger": "cron",
		"other":            "x",
	})
	want := map[string]any{"status": "failed", "reason": "empty_output", "sessionUsage": map[string]any{"inputTokens": 1}, "scheduledTrigger": "cron"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

// TestNormalizeTurnTerminalKeepsResolved 有 resultText 或本轮已出 delta 时原样透传；其他状态原样透传。
func TestNormalizeTurnTerminalKeepsResolved(t *testing.T) {
	m := &Manager{}
	withText := map[string]any{"status": "resolved", "resultText": "done"}
	if got := m.normalizeTurnTerminal("s1", withText); got["status"] != "resolved" {
		t.Fatalf("with text: %v", got)
	}
	cancelled := map[string]any{"status": "cancelled"}
	if got := m.normalizeTurnTerminal("s1", cancelled); got["status"] != "cancelled" {
		t.Fatalf("cancelled: %v", got)
	}
	m.markPromptTurnDelta("s1")
	if got := m.normalizeTurnTerminal("s1", map[string]any{"status": "resolved"}); got["status"] != "resolved" {
		t.Fatalf("after delta: %v", got)
	}
	if got := m.normalizeTurnTerminal("s2", map[string]any{"status": "resolved"}); got["status"] != "failed" {
		t.Fatalf("delta is per session: %v", got)
	}
	m2 := &Manager{}
	m2.mu.Lock()
	st := m2.turnState("s-tool")
	st.ToolUseSlot = map[string]int{"t1": 1}
	m2.mu.Unlock()
	if got := m2.normalizeTurnTerminal("s-tool", map[string]any{"status": "resolved"}); got["status"] != "resolved" {
		t.Fatalf("after tool: %v", got)
	}
}

// TestLoopPermissionData agentloop 权限事件映射为前端 permission.request 字段。
func TestLoopPermissionData(t *testing.T) {
	got := loopPermissionData(map[string]any{
		"requestId":   "r1",
		"toolName":    "CreatePlan",
		"toolUseId":   "tu1",
		"description": "plan",
		"input":       map[string]any{"plan": "p"},
	})
	want := map[string]any{"requestId": "r1", "title": "CreatePlan", "toolCallId": "tu1", "message": "plan", "input": map[string]any{"plan": "p"}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if got := loopPermissionData(nil); len(got) != 0 {
		t.Fatalf("nil: %v", got)
	}
}
