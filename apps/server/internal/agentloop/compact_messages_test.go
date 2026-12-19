package agentloop

import "testing"

// 系统消息不进模型上下文；纯图用户消息保留；空文本用户消息丢弃。
func TestMessagesToLLMSkipsSystemKeepsImages(t *testing.T) {
	t.Parallel()
	sys := Message{Type: "system", Message: Payload{Role: "user", Content: []Block{{Type: "text", Text: "sys"}}}}
	img := Message{
		Type: "user",
		Message: Payload{Role: "user", Content: []Block{{
			Type:   "text",
			Images: []ImageBlob{{MIME: "image/png", Base64: "AAAA"}},
		}}},
	}
	out := messagesToLLM([]Message{
		sys,
		img,
		newUserTextMessage("   "),
		newUserTextMessage("hello"),
	})
	if len(out) != 2 {
		t.Fatalf("want 2 messages (image user + hello), got %d: %+v", len(out), out)
	}
	if out[0].Role != "user" || len(out[0].Content) != 1 || len(out[0].Content[0].Images) != 1 {
		t.Fatalf("image user not preserved: %+v", out[0])
	}
	if out[0].Content[0].Images[0].MIME != "image/png" || out[0].Content[0].Images[0].Base64 != "AAAA" {
		t.Fatalf("image payload changed: %+v", out[0].Content[0].Images[0])
	}
	if out[1].Content[0].Text != "hello" {
		t.Fatalf("second message = %+v", out[1])
	}
}

// 连续 assistant（无工具调用）也要并成一条，文本顺序不变。
func TestMessagesToLLMMergesConsecutiveAssistants(t *testing.T) {
	t.Parallel()
	out := messagesToLLM([]Message{
		newUserTextMessage("hi"),
		newAssistantMessage([]Block{{Type: "text", Text: "a"}}),
		newAssistantMessage([]Block{{Type: "thinking", Text: "b"}}),
		newAssistantMessage([]Block{{Type: "text", Text: "c"}}),
	})
	if len(out) != 2 {
		t.Fatalf("want 2 messages, got %d: %+v", len(out), out)
	}
	if out[1].Role != "assistant" || len(out[1].Content) != 3 {
		t.Fatalf("merged assistant=%+v", out[1])
	}
	if out[1].Content[0].Text != "a" || out[1].Content[1].Text != "b" || out[1].Content[2].Text != "c" {
		t.Fatalf("assistant text order changed: %+v", out[1].Content)
	}
}

// 同一 tool_use id 重复出现时去重，且只补一条错误结果。
func TestMessagesToLLMDedupesDuplicateToolUse(t *testing.T) {
	t.Parallel()
	dup := Block{Type: "tool_use", ID: "call_1", Name: "Read", Input: map[string]any{"path": "a"}}
	out := messagesToLLM([]Message{
		newUserTextMessage("go"),
		newAssistantMessage([]Block{dup}),
		newAssistantMessage([]Block{dup}),
	})
	if len(out) != 3 {
		t.Fatalf("want 3 messages, got %d: %+v", len(out), out)
	}
	uses := 0
	for _, b := range out[1].Content {
		if b.Type == "tool_use" {
			uses++
		}
	}
	if uses != 1 {
		t.Fatalf("duplicate tool_use not deduped: %+v", out[1].Content)
	}
	last := out[2]
	if last.Role != "user" || len(last.Content) != 1 || last.Content[0].ToolUseID != "call_1" || !last.Content[0].IsError {
		t.Fatalf("sealed result=%+v", last)
	}
	if last.Content[0].Content != sealedToolResultMsg {
		t.Fatalf("sealed content=%v", last.Content[0].Content)
	}
}

// 没有前置 tool_use 的 tool_result（孤儿）直接丢弃。
func TestCoalesceToolRoundsDropsOrphanToolResult(t *testing.T) {
	t.Parallel()
	orphan := Message{
		Type: "user",
		Message: Payload{Role: "user", Content: []Block{{
			Type:      "tool_result",
			ToolUseID: "ghost",
			Content:   "late",
		}}},
	}
	out := messagesToLLM([]Message{orphan, newUserTextMessage("hello")})
	if len(out) != 1 || out[0].Role != "user" || out[0].Content[0].Text != "hello" {
		t.Fatalf("orphan tool result not dropped: %+v", out)
	}
}

func TestUserMessageEmptyForLLM(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		msg  Message
		want bool
	}{
		{"non-user", newAssistantMessage([]Block{{Type: "text", Text: ""}}), false},
		{"empty text", newUserTextMessage(""), true},
		{"blank text", newUserTextMessage("  \n "), true},
		{"text present", newUserTextMessage("hi"), false},
		{"tool result", Message{Type: "user", Message: Payload{Role: "user", Content: []Block{{Type: "tool_result", ToolUseID: "x"}}}}, false},
		{"image only", Message{Type: "user", Message: Payload{Role: "user", Content: []Block{{Type: "text", Images: []ImageBlob{{MIME: "image/png", Base64: "AA"}}}}}}, false},
		{"unknown block with tool use id", Message{Type: "user", Message: Payload{Role: "user", Content: []Block{{Type: "custom", ToolUseID: "t"}}}}, false},
		{"unknown block empty", Message{Type: "user", Message: Payload{Role: "user", Content: []Block{{Type: "custom"}}}}, true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := userMessageEmptyForLLM(tc.msg); got != tc.want {
				t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
			}
		})
	}
}
