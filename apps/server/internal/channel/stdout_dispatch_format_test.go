package channel

import (
	"testing"

	"autoai/agent/internal/runner"
)

func TestRebaseContextUsageTotal(t *testing.T) {
	if got := rebaseContextUsageTotal(nil, map[string]any{"totalTokens": 10}); got != nil {
		t.Fatalf("nil existing should return nil, got %#v", got)
	}
	convOnly := map[string]any{
		"totalTokens":  50,
		"rawMaxTokens": 100,
		"categories":   []any{map[string]any{"id": "conversation", "name": "Conversation", "tokens": 50}},
	}
	if got := rebaseContextUsageTotal(convOnly, map[string]any{"totalTokens": 60}); got != nil {
		t.Fatalf("conversation-only existing should return nil, got %#v", got)
	}
	existing := map[string]any{
		"totalTokens":  150,
		"rawMaxTokens": 1000,
		"categories": []any{
			map[string]any{"id": "tools", "name": "Tools", "tokens": 100},
			map[string]any{"id": "conversation", "name": "Conversation", "tokens": 50},
			map[string]any{"id": "bad", "name": "Bad", "tokens": 0},
			"not-a-map",
		},
	}
	got := rebaseContextUsageTotal(existing, map[string]any{"totalTokens": 300, "rawMaxTokens": 1000})
	if got == nil || got["totalTokens"] != 300 || got["rawMaxTokens"] != 1000 || got["percentage"] != 30.0 {
		t.Fatalf("unexpected rebase: %#v", got)
	}
	cats, ok := got["categories"].([]any)
	if !ok || len(cats) != 2 {
		t.Fatalf("unexpected categories: %#v", got["categories"])
	}
	conv := cats[1].(map[string]any)
	if conv["id"] != "conversation" || conv["tokens"] != 200 {
		t.Fatalf("unexpected conversation bucket: %#v", conv)
	}
	// 其它分项超过总量时残差夹到 0，不再追加 Conversation。
	over := rebaseContextUsageTotal(
		map[string]any{"rawMaxTokens": 100, "categories": []any{map[string]any{"id": "tools", "tokens": 120}}},
		map[string]any{"totalTokens": 80},
	)
	if over == nil || over["totalTokens"] != 80 || over["percentage"] != 80.0 {
		t.Fatalf("unexpected over rebase: %#v", over)
	}
	if cats, _ := over["categories"].([]any); len(cats) != 1 {
		t.Fatalf("residual 0 should not append conversation: %#v", over["categories"])
	}
	if got := rebaseContextUsageTotal(map[string]any{"categories": []any{}}, map[string]any{"totalTokens": 10}); got != nil {
		t.Fatalf("empty categories should return nil, got %#v", got)
	}
}

func TestStdoutDispatchScalarHelpers(t *testing.T) {
	cases := []struct {
		value any
		want  int
	}{
		{int(1), 1}, {int64(2), 2}, {float64(3.9), 3}, {"4", 0}, {nil, 0},
	}
	for _, tc := range cases {
		if got := intFromUsageMap(tc.value); got != tc.want {
			t.Errorf("intFromUsageMap(%#v)=%d want %d", tc.value, got, tc.want)
		}
	}
	if got := stringFromUsageMap("x"); got != "x" {
		t.Fatalf("stringFromUsageMap = %q", got)
	}
	if got := stringFromUsageMap(1); got != "" {
		t.Fatalf("stringFromUsageMap non-string = %q", got)
	}
}

func TestACPTranscriptMessages(t *testing.T) {
	msg := acpTranscriptMessage("assistant", "hi")
	if msg["type"] != "assistant" {
		t.Fatalf("unexpected type: %#v", msg)
	}
	body, _ := msg["message"].(map[string]any)
	content, _ := body["content"].([]any)
	block, _ := content[0].(map[string]any)
	if body["role"] != "assistant" || block["type"] != "text" || block["text"] != "hi" {
		t.Fatalf("unexpected message shape: %#v", msg)
	}
	user := acpUserPromptMessage("hello")
	if user["type"] != "user" || user["message"].(map[string]any)["role"] != "user" {
		t.Fatalf("unexpected user prompt message: %#v", user)
	}
}

func TestSnapshotDisplayNextIndex(t *testing.T) {
	if got := snapshotDisplayNextIndex(runner.RuntimeConfigSnapshot{NextIndex: 7, Messages: make([]map[string]any, 3)}); got != 7 {
		t.Fatalf("NextIndex should win, got %d", got)
	}
	if got := snapshotDisplayNextIndex(runner.RuntimeConfigSnapshot{Messages: make([]map[string]any, 3)}); got != 3 {
		t.Fatalf("fallback should be message count, got %d", got)
	}
}

func TestEmptyTurnTerminalToFailed(t *testing.T) {
	data := map[string]any{"status": "resolved", "sessionUsage": map[string]any{"totalTokens": 9}, "scheduledTrigger": true}
	out := emptyTurnTerminalToFailed(data, false)
	if out["status"] != "failed" || out["reason"] != "empty_output" {
		t.Fatalf("empty resolved should become failed(empty_output): %#v", out)
	}
	if out["sessionUsage"] == nil || out["scheduledTrigger"] != true {
		t.Fatalf("usage/scheduledTrigger should be preserved: %#v", out)
	}
	if data["status"] != "resolved" {
		t.Fatalf("input map must not be mutated: %#v", data)
	}
	if got := emptyTurnTerminalToFailed(data, true); got["status"] != "resolved" {
		t.Fatalf("sawWork should keep resolved: %#v", got)
	}
	withText := map[string]any{"status": "resolved", "resultText": "ok"}
	if got := emptyTurnTerminalToFailed(withText, false); got["status"] != "resolved" {
		t.Fatalf("non-empty result should keep resolved: %#v", got)
	}
	failed := map[string]any{"status": "failed", "reason": "x"}
	if got := emptyTurnTerminalToFailed(failed, false); got["reason"] != "x" {
		t.Fatalf("other status should pass through: %#v", got)
	}
}
