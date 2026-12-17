package agentloop

import (
	"strings"
	"testing"
)

// 会话历史重建后一条 tool_use 就是一条 assistant 消息；出站前必须并回一条，
// 否则 OpenAI / DeepSeek 会 400：assistant 带 tool_calls 后面必须紧跟每个 id 的 tool 消息。
func TestMessagesToLLMDropsEmptyResumeUser(t *testing.T) {
	t.Parallel()
	out := messagesToLLM([]Message{
		newUserTextMessage("earlier"),
		newAssistantMessage([]Block{{Type: "text", Text: "running"}}),
		newUserTextMessage(""), // resume UI marker
		newAssistantMessage([]Block{{Type: "text", Text: "continued"}}),
	})
	for _, m := range out {
		if m.Role != "user" {
			continue
		}
		for _, b := range m.Content {
			if b.Type == "text" && strings.TrimSpace(b.Text) == "" {
				t.Fatalf("empty resume user leaked: %+v", out)
			}
		}
	}
	if len(out) < 2 || out[0].Role != "user" || out[0].Content[0].Text != "earlier" {
		t.Fatalf("out=%+v", out)
	}
	var joined string
	for _, m := range out {
		if m.Role != "assistant" {
			continue
		}
		for _, b := range m.Content {
			joined += b.Text
		}
	}
	if !strings.Contains(joined, "running") || !strings.Contains(joined, "continued") {
		t.Fatalf("assistants missing after drop: %q out=%+v", joined, out)
	}
}

func TestMessagesToLLMMergesSplitToolCalls(t *testing.T) {
	t.Parallel()
	out := messagesToLLM([]Message{
		newUserTextMessage("跑一下"),
		newAssistantMessage([]Block{{Type: "text", Text: "看看"}}),
		newAssistantMessage([]Block{{Type: "tool_use", ID: "call_1", Name: "Read", Input: map[string]any{"path": "a"}}}),
		newAssistantMessage([]Block{{Type: "tool_use", ID: "call_2", Name: "Grep", Input: map[string]any{"pattern": "b"}}}),
		newToolResultMessage("call_1", "A", false, nil, 0),
		newToolResultMessage("call_2", "B", false, nil, 0),
	})
	if len(out) != 4 {
		t.Fatalf("want 4 messages, got %d: %+v", len(out), out)
	}
	if out[1].Role != "assistant" {
		t.Fatalf("merged assistant role=%q", out[1].Role)
	}
	var text, uses int
	for _, b := range out[1].Content {
		switch b.Type {
		case "text":
			text++
		case "tool_use":
			uses++
		}
	}
	if text != 1 || uses != 2 {
		t.Fatalf("merged assistant should keep 1 text + 2 tool_use, got text=%d uses=%d", text, uses)
	}
	if out[2].Content[0].ToolUseID != "call_1" || out[3].Content[0].ToolUseID != "call_2" {
		t.Fatalf("tool results order changed: %+v", out[2:])
	}
}

func TestMessagesToLLMFillsMissingToolResult(t *testing.T) {
	t.Parallel()
	out := messagesToLLM([]Message{
		newUserTextMessage("跑一下"),
		newAssistantMessage([]Block{{Type: "tool_use", ID: "call_1", Name: "Read", Input: map[string]any{"path": "a"}}}),
		newAssistantMessage([]Block{{Type: "tool_use", ID: "call_2", Name: "Grep", Input: map[string]any{"pattern": "b"}}}),
		newToolResultMessage("call_1", "A", false, nil, 0),
	})
	if len(out) != 4 {
		t.Fatalf("want 4 messages, got %d: %+v", len(out), out)
	}
	if out[2].Content[0].ToolUseID != "call_1" {
		t.Fatalf("existing tool result should stay first: %+v", out[2].Content[0])
	}
	last := out[3]
	if last.Role != "user" || len(last.Content) != 1 {
		t.Fatalf("synthetic tool result=%+v", last)
	}
	if last.Content[0].Type != "tool_result" || last.Content[0].ToolUseID != "call_2" || !last.Content[0].IsError {
		t.Fatalf("synthetic tool result block=%+v", last.Content[0])
	}
}

func TestMessagesToLLMDropsLateOrphanToolResults(t *testing.T) {
	t.Parallel()
	// 真实事故形态（b5bdc491）：A/B 并行后只先回来 A，中间又开了新一轮 C，B 迟到挂到 C 后面 → 400。
	out := messagesToLLM([]Message{
		newUserTextMessage("跑一下"),
		newAssistantMessage([]Block{{Type: "tool_use", ID: "A", Name: "Bash", Input: map[string]any{"command": "1"}}}),
		newAssistantMessage([]Block{{Type: "thinking", Text: "next"}}),
		newAssistantMessage([]Block{{Type: "tool_use", ID: "B", Name: "Bash", Input: map[string]any{"command": "2"}}}),
		newToolResultMessage("A", "ok-a", false, nil, 0),
		newAssistantMessage([]Block{{Type: "thinking", Text: "again"}}),
		newAssistantMessage([]Block{{Type: "tool_use", ID: "C", Name: "Bash", Input: map[string]any{"command": "3"}}}),
		newToolResultMessage("C", "ok-c", false, nil, 0),
		newToolResultMessage("B", "late-b", false, nil, 0),
	})
	var toolIDs []string
	for _, m := range out {
		for _, b := range m.Content {
			if b.Type == "tool_result" {
				toolIDs = append(toolIDs, b.ToolUseID)
			}
		}
	}
	// A 实收；B 在本轮补错误结果（迟到的 late-b 被丢）；C 实收。不得把 B 挂到 C 后。
	if len(toolIDs) != 3 || toolIDs[0] != "A" || toolIDs[1] != "B" || toolIDs[2] != "C" {
		t.Fatalf("tool results=%v", toolIDs)
	}
	for _, m := range out {
		for _, b := range m.Content {
			if b.Type == "tool_result" && b.ToolUseID == "B" && b.Content == "late-b" {
				t.Fatal("late orphan result B must be dropped")
			}
			if b.Type == "tool_result" && b.ToolUseID == "B" && !b.IsError {
				t.Fatal("missing B should be synthetic error")
			}
		}
	}
}
