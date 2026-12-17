package channel

import (
	"testing"

	"autoai/agent/internal/common/wsx"
)

func testACPManager() *Manager {
	return &Manager{
		turnStreams: map[string]*turnStreamState{},
		seq:         map[string]int{},
	}
}

func TestTranslateACPUpdateEmitsStreamingProgress(t *testing.T) {
	m := testACPManager()
	envs := m.translateACPUpdate("s1", "u1", map[string]any{
		"update": map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": "hello"},
		},
	})
	if len(envs) < 2 {
		t.Fatalf("envs=%d want >= 2 (progress + item.started)", len(envs))
	}
	if envs[0].Type != TypeTurnProgress {
		t.Fatalf("first type=%q want %q", envs[0].Type, TypeTurnProgress)
	}
	data, _ := envs[0].Data.(map[string]any)
	if phase, _ := data["phase"].(string); phase != "streaming" {
		t.Fatalf("phase=%q want streaming", phase)
	}
	if envs[1].Type != TypeItemStarted {
		t.Fatalf("second type=%q want %q", envs[1].Type, TypeItemStarted)
	}
}

func TestTranslateACPToolCallEmitsExecutingToolsProgress(t *testing.T) {
	m := testACPManager()
	envs := m.translateACPUpdate("s1", "u1", map[string]any{
		"update": map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    "tc1",
			"title":         "Read",
			"status":        "in_progress",
			"rawInput":      map[string]any{"path": "a.ts"},
		},
	})
	var progress *wsx.Envelope
	for i := range envs {
		if envs[i].Type == TypeTurnProgress {
			progress = &envs[i]
			break
		}
	}
	if progress == nil {
		t.Fatalf("missing turn.progress in %#v", envs)
	}
	data, _ := progress.Data.(map[string]any)
	if phase, _ := data["phase"].(string); phase != "executing_tools" {
		t.Fatalf("phase=%q want executing_tools", phase)
	}
	if name, _ := data["toolName"].(string); name == "" {
		t.Fatal("expected toolName on executing_tools progress")
	}
}

func TestTranslateACPToolCallUpdateSkipsDuplicateProgress(t *testing.T) {
	m := testACPManager()
	params := map[string]any{
		"update": map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    "tc1",
			"title":         "Bash",
			"status":        "in_progress",
		},
	}
	first := m.translateACPUpdate("s1", "u1", params)
	if countTurnProgress(first) != 1 {
		t.Fatalf("first progress count=%d want 1", countTurnProgress(first))
	}
	params["update"].(map[string]any)["sessionUpdate"] = "tool_call_update"
	params["update"].(map[string]any)["rawOutput"] = "tick"
	second := m.translateACPUpdate("s1", "u1", params)
	if countTurnProgress(second) != 0 {
		t.Fatalf("repeat update should not re-announce progress, got %d", countTurnProgress(second))
	}
}

func countTurnProgress(envs []wsx.Envelope) int {
	n := 0
	for _, env := range envs {
		if env.Type == TypeTurnProgress {
			n++
		}
	}
	return n
}
