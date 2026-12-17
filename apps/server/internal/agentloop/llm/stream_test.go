package llm

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestUsageFromChatCompletionsCachedTokens(t *testing.T) {
	t.Parallel()
	u := usageFromChatCompletions(map[string]any{
		"prompt_tokens":     100,
		"completion_tokens": 9,
		"prompt_tokens_details": map[string]any{
			"cached_tokens": 70,
		},
	})
	if u.InputTokens != 100 || u.OutputTokens != 9 || u.CacheReadTokens != 70 {
		t.Fatalf("usage=%+v", u)
	}
}

func TestEncodeChatCompletionsSetsToolChoice(t *testing.T) {
	t.Parallel()
	body := encodeChatCompletions("m", StreamRequest{
		System: "sys",
		Tools:  []ToolSpec{{Name: "Read", Description: "d", InputSchema: map[string]any{"type": "object"}}},
	})
	if body["tool_choice"] != "auto" {
		t.Fatalf("tool_choice=%v", body["tool_choice"])
	}
	tools, _ := body["tools"].([]map[string]any)
	if len(tools) != 1 {
		t.Fatalf("tools=%v", body["tools"])
	}
}

func TestEncodeChatCompletionsOmitsMaxTokensWhenZero(t *testing.T) {
	t.Parallel()
	body := encodeChatCompletions("glm-5.2", StreamRequest{System: "sys"})
	if _, ok := body["max_tokens"]; ok {
		t.Fatalf("max_tokens should be omitted when unset, got %v", body["max_tokens"])
	}
}

func TestEncodeChatCompletionsKeepsMaxTokens(t *testing.T) {
	t.Parallel()
	body := encodeChatCompletions("glm-5.2", StreamRequest{MaxTokens: DefaultMaxTokens})
	if body["max_tokens"] != DefaultMaxTokens {
		t.Fatalf("max_tokens=%v", body["max_tokens"])
	}
}

func TestEncodeChatCompletionsDisablesTemplateThinking(t *testing.T) {
	t.Parallel()
	// glm/qwen3 在 vLLM 上默认开启模板思考，且服务端不拆分 reasoning_content，
	// 思考会整段写进 content；这里断言请求侧已关闭它。
	for _, model := range []string{"glm-flash", "GLM-5.2", "qwen3-coder", "qwq-32b"} {
		body := encodeChatCompletions(model, StreamRequest{})
		kwargs, ok := body[thinkingTemplateKwargsKey].(map[string]any)
		if !ok || kwargs["enable_thinking"] != false {
			t.Fatalf("%s: expected enable_thinking=false, got %v", model, body[thinkingTemplateKwargsKey])
		}
	}
}

func TestEncodeChatCompletionsLeavesOtherModelsAlone(t *testing.T) {
	t.Parallel()
	for _, model := range []string{"gpt-4o", "claude-sonnet-4-6", "deepseek-r1", ""} {
		body := encodeChatCompletions(model, StreamRequest{})
		if _, ok := body[thinkingTemplateKwargsKey]; ok {
			t.Fatalf("%s: template kwargs should stay off, got %v", model, body[thinkingTemplateKwargsKey])
		}
	}
}

func TestApplyThinkingTemplateKwargsRespectsKeepThinkingEnv(t *testing.T) {
	t.Setenv("AGENTLOOP_KEEP_THINKING", "1")
	body := map[string]any{}
	applyThinkingTemplateKwargs(body, "glm-flash")
	if _, ok := body[thinkingTemplateKwargsKey]; ok {
		t.Fatalf("AGENTLOOP_KEEP_THINKING must keep thinking on, got %v", body)
	}
}

func TestDropUnsupportedThinkingKwargs(t *testing.T) {
	t.Parallel()
	body := map[string]any{thinkingTemplateKwargsKey: map[string]any{"enable_thinking": false}}
	if !dropUnsupportedThinkingKwargs(errors.New(`llm http 400: {"error":"unknown parameter chat_template_kwargs"}`), body) {
		t.Fatal("expected kwargs to be dropped")
	}
	if _, ok := body[thinkingTemplateKwargsKey]; ok {
		t.Fatalf("kwargs not removed: %v", body)
	}
	// 非参数错误不该触发重试（例如上下文超长）。
	body2 := map[string]any{thinkingTemplateKwargsKey: map[string]any{"enable_thinking": false}}
	if dropUnsupportedThinkingKwargs(errors.New("llm http 400: prompt too long"), body2) {
		t.Fatal("prompt-too-long must not drop kwargs")
	}
	if _, ok := body2[thinkingTemplateKwargsKey]; !ok {
		t.Fatalf("kwargs should stay for unrelated errors: %v", body2)
	}
}

func TestEncodeChatMessageUserTextWithImages(t *testing.T) {
	t.Parallel()
	rows := encodeChatMessage(Message{Role: "user", Content: []Block{
		{Type: "text", Text: "看看这张图", Images: []Image{{MIME: "image/png", Base64: "abc"}}},
	}})
	if len(rows) != 1 {
		t.Fatalf("rows=%d", len(rows))
	}
	parts, ok := rows[0]["content"].([]any)
	if !ok || len(parts) != 2 {
		t.Fatalf("content=%v", rows[0]["content"])
	}
	textPart, _ := parts[0].(map[string]any)
	if textPart["type"] != "text" || textPart["text"] != "看看这张图" {
		t.Fatalf("text part=%v", textPart)
	}
	imgPart, _ := parts[1].(map[string]any)
	if imgPart["type"] != "image_url" {
		t.Fatalf("image part=%v", imgPart)
	}
}

func TestEncodeChatMessageSplitsUserTextBlocks(t *testing.T) {
	t.Parallel()
	rows := encodeChatMessage(Message{Role: "user", Content: []Block{
		{Type: "text", Text: "a"},
		{Type: "text", Text: "b"},
	}})
	if len(rows) != 2 {
		t.Fatalf("rows=%v", rows)
	}
	if rows[0]["content"] != "a" || rows[1]["content"] != "b" {
		t.Fatalf("content=%v", rows)
	}
}

func TestEncodeChatMessageToolCallContentIsEmptyString(t *testing.T) {
	t.Parallel()
	rows := encodeChatMessage(Message{Role: "assistant", Content: []Block{
		{Type: "tool_use", ID: "c1", Name: "Read", Input: map[string]any{"path": "a.go"}},
	}})
	if len(rows) != 1 {
		t.Fatalf("rows=%v", rows)
	}
	if rows[0]["content"] != "" {
		t.Fatalf("content=%v want empty string, not null", rows[0]["content"])
	}
	if _, ok := rows[0]["tool_calls"]; !ok {
		t.Fatal("missing tool_calls")
	}
}

func TestResolveOpenAIEndpointUsesChatCompletions(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, url, mode string }{
		{"https://api.example.com/v1", "https://api.example.com/v1/chat/completions", "chat_completions"},
		{"http://203.0.113.46:8000/v1", "http://203.0.113.46:8000/v1/chat/completions", "chat_completions"},
		{"https://api.example.com/v1/chat/completions", "https://api.example.com/v1/chat/completions", "chat_completions"},
		{"https://api.openai.com/v1/responses", "https://api.openai.com/v1/responses", "responses"},
		{"https://proxy.example.com", "https://proxy.example.com/v1/chat/completions", "chat_completions"},
	}
	for _, tc := range cases {
		url, mode := resolveOpenAIEndpoint(tc.in)
		if url != tc.url || mode != tc.mode {
			t.Fatalf("resolveOpenAIEndpoint(%q)=(%q,%q) want (%q,%q)", tc.in, url, mode, tc.url, tc.mode)
		}
	}
}

func TestNewStreamerRejectsCursor(t *testing.T) {
	_, err := NewStreamer(Config{Protocol: "cursor"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestRawStringFromAnyKeepsSpace(t *testing.T) {
	t.Parallel()
	if rawStringFromAny(" ") != " " {
		t.Fatal("space-only chunk must be kept")
	}
	if stringFromAny(" ") != "" {
		t.Fatal("trimmed helper still strips id/name fields")
	}
}

func collectStream(parse func(chan StreamEvent, []byte) error, chunks []map[string]any) []StreamEvent {
	ch := make(chan StreamEvent, 16)
	for _, row := range chunks {
		raw, _ := json.Marshal(row)
		_ = parse(ch, raw)
	}
	close(ch)
	var out []StreamEvent
	for ev := range ch {
		out = append(out, ev)
	}
	return out
}

func collectChat(chunks []map[string]any) []StreamEvent {
	st := &chatCompletionsState{}
	return collectStream(func(ch chan StreamEvent, data []byte) error {
		return dispatchChatCompletions(ch, st, data)
	}, chunks)
}

func TestDispatchChatCompletionsKeepsArgumentSpaces(t *testing.T) {
	t.Parallel()
	events := collectChat([]map[string]any{
		{"choices": []any{map[string]any{"delta": map[string]any{
			"tool_calls": []any{map[string]any{
				"id": "c1", "function": map[string]any{"name": "Bash", "arguments": `{"command":"`},
			}},
		}}}},
		{"choices": []any{map[string]any{"delta": map[string]any{
			"tool_calls": []any{map[string]any{
				"function": map[string]any{"arguments": "ls"},
			}},
		}}}},
		{"choices": []any{map[string]any{"delta": map[string]any{
			"tool_calls": []any{map[string]any{
				"function": map[string]any{"arguments": " "},
			}},
		}}}},
		{"choices": []any{map[string]any{"delta": map[string]any{
			"tool_calls": []any{map[string]any{
				"function": map[string]any{"arguments": `-la"}`},
			}},
		}}}},
	})
	var args string
	var text string
	for _, ev := range events {
		args += ev.PartialJSON
		text += ev.Text
	}
	if args != `{"command":"ls -la"}` {
		t.Fatalf("args=%q", args)
	}
	_ = text
}

func TestDispatchChatCompletionsKeepsContentSpaces(t *testing.T) {
	t.Parallel()
	events := collectChat([]map[string]any{
		{"choices": []any{map[string]any{"delta": map[string]any{"content": "Go"}}}},
		{"choices": []any{map[string]any{"delta": map[string]any{"content": " "}}}},
		{"choices": []any{map[string]any{"delta": map[string]any{"content": "HTTP"}}}},
	})
	var text string
	for _, ev := range events {
		text += ev.Text
	}
	if text != "Go HTTP" {
		t.Fatalf("text=%q", text)
	}
}

func TestDispatchChatCompletionsReasoningIsThinking(t *testing.T) {
	t.Parallel()
	events := collectChat([]map[string]any{
		{"choices": []any{map[string]any{"delta": map[string]any{"reasoning_content": "plan"}}}},
		{"choices": []any{map[string]any{"delta": map[string]any{"content": "answer"}}}},
	})
	var think, text string
	for _, ev := range events {
		switch ev.Kind {
		case "thinking_delta":
			think += ev.Text
		case "text_delta":
			text += ev.Text
		}
	}
	if think != "plan" || text != "answer" {
		t.Fatalf("think=%q text=%q", think, text)
	}
}

func TestDispatchChatCompletionsThinkTags(t *testing.T) {
	t.Parallel()
	events := collectChat([]map[string]any{
		{"choices": []any{map[string]any{"delta": map[string]any{"content": "I'll look.</think>Here is the plan."}}}},
	})
	var think, text string
	for _, ev := range events {
		switch ev.Kind {
		case "thinking_delta":
			think += ev.Text
		case "text_delta":
			text += ev.Text
		}
	}
	if think != "I'll look." || text != "Here is the plan." {
		t.Fatalf("think=%q text=%q", think, text)
	}
}

// thinking 模式的模型要求把上一轮推理回传，否则 400
// 「The `reasoning_content` in the thinking mode must be passed back to the API.」
func TestEncodeChatMessagePassesBackThinking(t *testing.T) {
	t.Parallel()
	rows := encodeChatMessage(Message{Role: "assistant", Content: []Block{
		{Type: "thinking", Text: "secret cot"},
		{Type: "text", Text: "visible"},
	}})
	if len(rows) != 1 {
		t.Fatalf("%v", rows)
	}
	if rows[0]["content"] != "visible" {
		t.Fatalf("content=%v", rows[0]["content"])
	}
	if rows[0]["reasoning_content"] != "secret cot" {
		t.Fatalf("reasoning_content=%v", rows[0]["reasoning_content"])
	}
}

func TestEncodeChatMessagePassesBackThinkingWithToolCalls(t *testing.T) {
	t.Parallel()
	rows := encodeChatMessage(Message{Role: "assistant", Content: []Block{
		{Type: "thinking", Text: "plan"},
		{Type: "tool_use", ID: "call_1", Name: "Read", Input: map[string]any{"path": "a.go"}},
	}})
	if len(rows) != 1 {
		t.Fatalf("%v", rows)
	}
	if rows[0]["reasoning_content"] != "plan" {
		t.Fatalf("reasoning_content=%v", rows[0]["reasoning_content"])
	}
	if calls, _ := rows[0]["tool_calls"].([]map[string]any); len(calls) != 1 {
		t.Fatalf("tool_calls=%v", rows[0]["tool_calls"])
	}
}

func TestEncodeChatMessageOmitsReasoningWhenAbsent(t *testing.T) {
	t.Parallel()
	rows := encodeChatMessage(Message{Role: "assistant", Content: []Block{
		{Type: "text", Text: "visible"},
	}})
	if _, ok := rows[0]["reasoning_content"]; ok {
		t.Fatalf("reasoning_content should stay absent, got %v", rows[0]["reasoning_content"])
	}
}
