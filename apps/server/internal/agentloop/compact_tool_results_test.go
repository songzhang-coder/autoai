package agentloop

import (
	"testing"

	"autoai/agent/internal/agentloop/llm"
)

func toolUseBlock(id, name string) llm.Block {
	return llm.Block{Type: "tool_use", ID: id, Name: name}
}

func toolResultBlock(id string) llm.Block {
	return llm.Block{Type: "tool_result", ToolUseID: id}
}

func llmToolUse(id, name string) llm.Block {
	return llm.Block{Type: "tool_use", ID: id, Name: name}
}

func llmToolResult(id string) llm.Block {
	return llm.Block{Type: "tool_result", ToolUseID: id}
}

// sealMissingToolResults 只给缺失的 tool_use 补 tool_result，原有结果与顺序保持不变。
func TestSealMissingToolResults(t *testing.T) {
	msgs := []Message{
		newUserTextMessage("hi"),
		newAssistantMessage([]Block{{Type: "tool_use", ID: "a", Name: "Read"}, {Type: "tool_use", ID: "b", Name: "Bash"}}),
		newToolResultMessage("a", "ok", false, nil, 1),
	}
	out := sealMissingToolResults(msgs, "")
	if len(out) != 4 {
		t.Fatalf("want 4 messages, got %d", len(out))
	}
	last := out[3]
	if last.Message.Content[0].Type != "tool_result" || last.Message.Content[0].ToolUseID != "b" {
		t.Fatalf("expected sealed tool_result for b, got %+v", last.Message.Content)
	}
	if last.Message.Content[0].Content != sealedToolResultMsg || !last.Message.Content[0].IsError {
		t.Fatalf("unexpected sealed payload: %+v", last.Message.Content[0])
	}
	// 全都有结果时不追加。
	complete := sealMissingToolResults(out, "")
	if len(complete) != len(out) {
		t.Fatalf("complete history must stay unchanged, got %d", len(complete))
	}
}

// 自定义 reason 会写入补出的 tool_result 文本。
func TestSealMissingToolResultsCustomReason(t *testing.T) {
	msgs := []Message{
		newAssistantMessage([]Block{{Type: "tool_use", ID: "x", Name: "Read"}}),
	}
	out := sealMissingToolResults(msgs, "interrupted")
	if len(out) != 2 || out[1].Message.Content[0].Content != "interrupted" {
		t.Fatalf("unexpected out: %+v", out)
	}
}

func TestGroupMessagesByAPIRound(t *testing.T) {
	msgs := []Message{
		newUserTextMessage("u1"),
		{Type: "assistant", RoundID: "r1", Message: Payload{Role: "assistant"}},
		{Type: "assistant", RoundID: "r2", Message: Payload{Role: "assistant"}},
	}
	groups := groupMessagesByAPIRound(msgs)
	if len(groups) != 3 {
		t.Fatalf("want 3 groups, got %d", len(groups))
	}
	if len(groups[0]) != 1 || len(groups[1]) != 1 || len(groups[2]) != 1 {
		t.Fatalf("unexpected group sizes: %d/%d/%d", len(groups[0]), len(groups[1]), len(groups[2]))
	}

	// 无 round id 时用 uuid 兜底分组。
	msgs = []Message{
		{Type: "assistant", UUID: "u1", Message: Payload{Role: "assistant"}},
		{Type: "assistant", UUID: "u2", Message: Payload{Role: "assistant"}},
	}
	if got := groupMessagesByAPIRound(msgs); len(got) != 2 {
		t.Fatalf("uuid fallback want 2 groups, got %d", len(got))
	}
}

func TestToolIDHelpers(t *testing.T) {
	assistant := llm.Message{Role: "assistant", Content: []llm.Block{llmToolUse("a", "Read"), llmToolUse("b", "Read"), llmToolUse("", "Read")}}
	if got := toolUseIDs(assistant); len(got) != 2 {
		t.Fatalf("toolUseIDs want 2, got %d", len(got))
	}
	result := llm.Message{Role: "user", Content: []llm.Block{llmToolResult("a")}}
	if ids := toolResultIDs(result); len(ids) != 1 || ids[0] != "a" {
		t.Fatalf("toolResultIDs unexpected: %v", ids)
	}
	if !hasToolResult(result) || hasToolResult(assistant) {
		t.Fatalf("hasToolResult mismatch")
	}

	pending := map[string]struct{}{"a": {}, "b": {}, "c": {}}
	missing := missingToolResultIDs(assistant, pending)
	if len(missing) != 2 || missing[0] != "a" || missing[1] != "b" {
		t.Fatalf("missingToolResultIDs unexpected: %v", missing)
	}
}

func TestDedupeAndFilterToolBlocks(t *testing.T) {
	blocks := dedupeToolUseBlocks([]llm.Block{llmToolUse("a", "Read"), llmToolUse("a", "Read"), llmToolUse("", "Read"), llmToolUse("b", "Bash")})
	if len(blocks) != 2 || blocks[0].ID != "a" || blocks[1].ID != "b" {
		t.Fatalf("dedupe unexpected: %+v", blocks)
	}

	pending := map[string]struct{}{"a": {}}
	filtered := filterToolResults(llm.Message{Role: "user", Content: []llm.Block{llmToolResult("a"), llmToolResult("b"), {Type: "text", Text: "keep?"}}}, pending)
	if len(filtered.Content) != 1 || filtered.Content[0].ToolUseID != "a" {
		t.Fatalf("filterToolResults unexpected: %+v", filtered.Content)
	}

	if !isAssistantMessage(newAssistantMessage(nil)) {
		t.Fatalf("assistant message must be detected")
	}
	if !messageHasToolResult(newToolResultMessage("a", "c", false, nil, 0)) {
		t.Fatalf("tool result message must be detected")
	}
}
