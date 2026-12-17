package channel

import "testing"

func TestTakeRecallNote(t *testing.T) {
	m := &Manager{recallNotes: map[string][]string{"s1": {"第一条", "第二条"}}}
	want := "<recalled_messages>\n用户撤回了下列消息及你之后的回复与操作，后续以本条消息为准：\n- 第一条\n- 第二条\n</recalled_messages>"
	if got := m.takeRecallNote("s1"); got != want {
		t.Fatalf("note = %q", got)
	}
	if got := m.takeRecallNote("s1"); got != "" {
		t.Fatalf("note should be consumed once, got %q", got)
	}
}

func TestUserMessageText(t *testing.T) {
	msg := map[string]any{"type": "user", "message": map[string]any{"content": []any{
		map[string]any{"type": "text", "text": " 你好 "},
		map[string]any{"type": "tool_result", "content": "ok"},
	}}}
	if got := userMessageText(msg); got != "你好" {
		t.Fatalf("text = %q", got)
	}
}

func TestHasToolCall(t *testing.T) {
	text := map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
		map[string]any{"type": "text", "text": "ok"},
	}}}
	tool := map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_use", "id": "t1"},
	}}}
	if hasToolCall([]map[string]any{text, nil}) {
		t.Fatal("plain text should be recallable")
	}
	if !hasToolCall([]map[string]any{text, tool}) {
		t.Fatal("tool_use should block recall")
	}
}
