package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

var (
	errMissingBaseURL = errors.New("llm baseUrl is required")
)

func errMissing(msg string) error { return errors.New(msg) }

// OpenAIStreamer 调用 OpenAI Responses 或 chat/completions SSE。
type OpenAIStreamer struct {
	Config Config
}

func (s OpenAIStreamer) Stream(ctx context.Context, req StreamRequest) (<-chan StreamEvent, error) {
	url, mode := resolveOpenAIEndpoint(s.Config.BaseURL)
	if url == "" {
		return nil, errMissingBaseURL
	}
	model := req.Model
	if model == "" {
		model = s.Config.Model
	}
	var body map[string]any
	if mode == "chat_completions" {
		body = encodeChatCompletions(model, req)
	} else {
		body = encodeResponses(model, req)
	}
	ch := make(chan StreamEvent, 32)
	go func() {
		defer close(ch)
		rc, err := doStreamPOST(ctx, url, authHeaders(s.Config, false), body)
		if err != nil && dropUnsupportedThinkingKwargs(err, body) {
			// 该服务端不认 chat_template_kwargs：去掉后重试一次，避免为了统一输出格式而牺牲可用性。
			rc, err = doStreamPOST(ctx, url, authHeaders(s.Config, false), body)
		}
		if err != nil {
			emitErr(ch, err)
			return
		}
		defer rc.Close()
		var parse func(chan StreamEvent, []byte) error
		if mode == "chat_completions" {
			state := &chatCompletionsState{}
			parse = func(ch chan StreamEvent, data []byte) error {
				return dispatchChatCompletions(ch, state, data)
			}
		} else {
			state := &responsesState{callIndex: map[string]int{}}
			parse = func(ch chan StreamEvent, data []byte) error {
				return dispatchResponses(ch, state, data)
			}
		}
		if err := readSSE(ctx, rc, func(_ string, data []byte) error {
			return parse(ch, data)
		}); err != nil && err != io.EOF {
			emitErr(ch, err)
		}
	}()
	return ch, nil
}

type chatCompletionsState struct {
	inThink bool
	tagBuf  string
}

func dispatchChatCompletions(ch chan StreamEvent, st *chatCompletionsState, data []byte) error {
	if st == nil {
		st = &chatCompletionsState{}
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil
	}
	if errObj, ok := payload["error"].(map[string]any); ok && errObj != nil {
		msg := stringFromAny(errObj["message"])
		if msg == "" {
			msg = "openai chat completions error"
		}
		ch <- StreamEvent{Kind: "error", Err: errors.New(msg)}
		return nil
	}
	choices, _ := payload["choices"].([]any)
	for _, raw := range choices {
		choice, _ := raw.(map[string]any)
		if choice == nil {
			continue
		}
		delta, _ := choice["delta"].(map[string]any)
		if delta != nil {
			if t := chatReasoningDelta(delta); t != "" {
				ch <- StreamEvent{Kind: "thinking_delta", Text: t}
			}
			if t := chatContentDelta(delta); t != "" {
				emitThinkTaggedContent(ch, st, t)
			}
			if calls, ok := delta["tool_calls"].([]any); ok {
				for _, c := range calls {
					row, _ := c.(map[string]any)
					if row == nil {
						continue
					}
					id := stringFromAny(row["id"])
					fn, _ := row["function"].(map[string]any)
					name := ""
					args := ""
					if fn != nil {
						name = stringFromAny(fn["name"])
						args = rawStringFromAny(fn["arguments"])
					}
					if id != "" || name != "" {
						ch <- StreamEvent{Kind: "tool_start", ToolID: id, ToolName: name}
					}
					if args != "" {
						ch <- StreamEvent{Kind: "tool_delta", ToolID: id, PartialJSON: args}
					}
				}
			}
		}
		if reason := stringFromAny(choice["finish_reason"]); reason != "" {
			stop := reason
			if reason == "tool_calls" {
				stop = "tool_use"
			}
			ch <- StreamEvent{Kind: "stop", StopReason: stop}
		}
	}
	if usage, ok := payload["usage"].(map[string]any); ok && usage != nil {
		ch <- StreamEvent{Kind: "usage", Usage: usageFromChatCompletions(usage)}
	}
	return nil
}

// usageFromChatCompletions 解析 chat/completions usage，含 prompt_tokens_details.cached_tokens。
func usageFromChatCompletions(usage map[string]any) Usage {
	out := Usage{
		InputTokens:  intFromAny(usage["prompt_tokens"]),
		OutputTokens: intFromAny(usage["completion_tokens"]),
	}
	out.CacheReadTokens = cachedTokensFromDetails(usage["prompt_tokens_details"])
	if out.CacheReadTokens == 0 {
		out.CacheReadTokens = intFromAny(usage["cached_tokens"])
	}
	return out
}

// usageFromResponses 解析 Responses API usage。
func usageFromResponses(usage map[string]any) Usage {
	out := Usage{
		InputTokens:  intFromAny(usage["input_tokens"]),
		OutputTokens: intFromAny(usage["output_tokens"]),
	}
	out.CacheReadTokens = cachedTokensFromDetails(usage["input_tokens_details"])
	if out.CacheReadTokens == 0 {
		out.CacheReadTokens = cachedTokensFromDetails(usage["prompt_tokens_details"])
	}
	return out
}

func cachedTokensFromDetails(raw any) int {
	details, _ := raw.(map[string]any)
	if details == nil {
		return 0
	}
	if n := intFromAny(details["cached_tokens"]); n > 0 {
		return n
	}
	return intFromAny(details["cache_read_input_tokens"])
}

func chatReasoningDelta(delta map[string]any) string {
	if t := rawStringFromAny(delta["reasoning_content"]); t != "" {
		return t
	}
	return rawStringFromAny(delta["reasoning"])
}

func chatContentDelta(delta map[string]any) string {
	switch v := delta["content"].(type) {
	case string:
		return v
	case []any:
		var b strings.Builder
		for _, part := range v {
			switch row := part.(type) {
			case string:
				b.WriteString(row)
			case map[string]any:
				b.WriteString(rawStringFromAny(row["text"]))
			}
		}
		return b.String()
	default:
		return ""
	}
}

func emitThinkTaggedContent(ch chan StreamEvent, st *chatCompletionsState, chunk string) {
	s := st.tagBuf + chunk
	st.tagBuf = ""
	for s != "" {
		if st.inThink {
			i := strings.Index(s, "</think>")
			if i < 0 {
				keep, rest := holdPartialTag(s, "</think>")
				if keep != "" {
					ch <- StreamEvent{Kind: "thinking_delta", Text: keep}
				}
				st.tagBuf = rest
				return
			}
			if i > 0 {
				ch <- StreamEvent{Kind: "thinking_delta", Text: s[:i]}
			}
			st.inThink = false
			s = s[i+len("</think>"):]
			continue
		}
		open := strings.Index(s, "<think>")
		closeTag := strings.Index(s, "</think>")
		if open >= 0 && (closeTag < 0 || open < closeTag) {
			if open > 0 {
				ch <- StreamEvent{Kind: "text_delta", Text: s[:open]}
			}
			st.inThink = true
			s = s[open+len("<think>"):]
			continue
		}
		if closeTag >= 0 {
			if closeTag > 0 {
				ch <- StreamEvent{Kind: "thinking_delta", Text: s[:closeTag]}
			}
			s = s[closeTag+len("</think>"):]
			continue
		}
		keep, rest := holdPartialTag(s, "<think>")
		if rest == "" {
			keep, rest = holdPartialTag(s, "</think>")
		}
		if rest != "" {
			if keep != "" {
				ch <- StreamEvent{Kind: "text_delta", Text: keep}
			}
			st.tagBuf = rest
			return
		}
		ch <- StreamEvent{Kind: "text_delta", Text: s}
		return
	}
}

func holdPartialTag(s, tag string) (keep, rest string) {
	max := len(tag) - 1
	if max > len(s) {
		max = len(s)
	}
	for n := max; n > 0; n-- {
		if strings.HasPrefix(tag, s[len(s)-n:]) {
			return s[:len(s)-n], s[len(s)-n:]
		}
	}
	return s, ""
}

type responsesState struct {
	callIndex map[string]int
}

func dispatchResponses(ch chan StreamEvent, st *responsesState, data []byte) error {
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil
	}
	typ := stringFromAny(payload["type"])
	switch typ {
	case "response.output_text.delta":
		ch <- StreamEvent{Kind: "text_delta", Text: rawStringFromAny(payload["delta"])}
	case "response.reasoning.delta", "response.reasoning_summary_text.delta":
		if t := rawStringFromAny(payload["delta"]); t != "" {
			ch <- StreamEvent{Kind: "thinking_delta", Text: t}
		}
	case "response.function_call_arguments.delta":
		ch <- StreamEvent{
			Kind:        "tool_delta",
			ToolID:      stringFromAny(payload["item_id"]),
			PartialJSON: rawStringFromAny(payload["delta"]),
		}
	case "response.output_item.added":
		item, _ := payload["item"].(map[string]any)
		if item == nil {
			return nil
		}
		if stringFromAny(item["type"]) == "function_call" {
			ch <- StreamEvent{
				Kind:     "tool_start",
				ToolID:   firstNonEmpty(stringFromAny(item["call_id"]), stringFromAny(item["id"])),
				ToolName: stringFromAny(item["name"]),
			}
		}
	case "response.output_item.done":
		item, _ := payload["item"].(map[string]any)
		if item != nil && stringFromAny(item["type"]) == "function_call" {
			ch <- StreamEvent{Kind: "tool_stop", ToolID: firstNonEmpty(stringFromAny(item["call_id"]), stringFromAny(item["id"]))}
		}
	case "response.completed":
		resp, _ := payload["response"].(map[string]any)
		usage, _ := resp["usage"].(map[string]any)
		ev := StreamEvent{Kind: "stop", StopReason: "end_turn", ResponseID: stringFromAny(resp["id"])}
		if usage != nil {
			ev.Usage = usageFromResponses(usage)
		}
		ch <- ev
	case "error", "response.error":
		msg := stringFromAny(payload["message"])
		if msg == "" {
			if errObj, ok := payload["error"].(map[string]any); ok {
				msg = stringFromAny(errObj["message"])
			}
		}
		if msg == "" {
			msg = "openai responses error"
		}
		ch <- StreamEvent{Kind: "error", Err: errors.New(msg)}
	}
	return nil
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
