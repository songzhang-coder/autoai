package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"

	"autoai/agent/internal/llmenv"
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

func resolveOpenAIEndpoint(baseURL string) (url string, mode string) {
	normalized := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if normalized == "" {
		return "", ""
	}
	if strings.Contains(normalized, "/chat/completions") {
		return normalized, "chat_completions"
	}
	if strings.Contains(normalized, "/responses") {
		return normalized, "responses"
	}
	// OpenAI 兼容网关的渠道挂在 chat/completions 上。
	// /v1 接到 /responses 会 10132「无可用渠道」（glm-5.2 即此）。
	return llmenv.ResolveChatCompletionsURL(baseURL), "chat_completions"
}

func encodeChatCompletions(model string, req StreamRequest) map[string]any {
	msgs := make([]map[string]any, 0, len(req.Messages)+1)
	if req.System != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": req.System})
	}
	// tool 消息必须紧挨在带 tool_calls 的 assistant 之后；截图不能插在两条 tool 中间。
	// 策略：本轮连续 tool_result 只发 role=tool 文本，截图攒到 streak 结束后一条 user 多模态消息。
	var visionParts []any
	flushVision := func() {
		if len(visionParts) == 0 {
			return
		}
		parts := make([]any, 0, 1+len(visionParts))
		parts = append(parts, map[string]any{
			"type": "text",
			"text": "工具回传截图如下，请根据画面作答。",
		})
		parts = append(parts, visionParts...)
		msgs = append(msgs, map[string]any{"role": "user", "content": parts})
		visionParts = nil
	}
	for _, m := range req.Messages {
		if isToolResultOnly(m) {
			for _, b := range m.Content {
				if b.Type != "tool_result" {
					continue
				}
				msgs = append(msgs, map[string]any{
					"role":         "tool",
					"tool_call_id": b.ToolUseID,
					"content":      b.Content,
				})
				visionParts = append(visionParts, chatImageParts(b)...)
			}
			continue
		}
		flushVision()
		msgs = append(msgs, encodeChatMessage(m)...)
	}
	flushVision()
	body := map[string]any{
		"model":    model,
		"messages": msgs,
		"stream":   true,
	}
	// 对齐 TS translateToChatCompletionsBody：仅在有正数时带 max_tokens。
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			schema := t.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        t.Name,
					"description": t.Description,
					"parameters":  schema,
				},
			})
		}
		body["tools"] = tools
		body["tool_choice"] = "auto"
	}
	applyThinkingTemplateKwargs(body, model)
	return body
}

func isToolResultOnly(m Message) bool {
	if m.Role != "user" || len(m.Content) == 0 {
		return false
	}
	for _, b := range m.Content {
		if b.Type != "tool_result" {
			return false
		}
	}
	return true
}

// thinkingTemplateKwargsKey 是 vLLM 系推理服务用来开关「模板思考」的请求字段。
const thinkingTemplateKwargsKey = "chat_template_kwargs"

// applyThinkingTemplateKwargs 关闭「思考直接写进正文」的模型族。
//
// 实测（2026-09-23，glm-flash @ 自建 vLLM 网关）：模板默认开启思考但服务端没启用 reasoning parser，
// delta.reasoning_content 恒为 null，思考全文落在 message.content 里——用户看到的答复就是模型的草稿纸
// （“1. 分析用户请求… 8. 选择最佳方案…”），真正的结论埋在最后几行。
// 带上 chat_template_kwargs.enable_thinking=false 后，同一个问题直接返回结论；需要保留原始思考时设置
// AGENTLOOP_KEEP_THINKING=1。
func applyThinkingTemplateKwargs(body map[string]any, model string) {
	if body == nil || !isInlineThinkingModel(model) {
		return
	}
	if isEnvTruthyValue(os.Getenv("AGENTLOOP_KEEP_THINKING")) {
		return
	}
	body[thinkingTemplateKwargsKey] = map[string]any{"enable_thinking": false}
}

// isInlineThinkingModel 命中「模板默认思考、服务端不拆分 reasoning_content」的模型族。
func isInlineThinkingModel(model string) bool {
	name := strings.ToLower(strings.TrimSpace(model))
	if name == "" {
		return false
	}
	for _, prefix := range []string{"glm", "qwen3", "qwq"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// dropUnsupportedThinkingKwargs 服务端拒绝该字段（未知参数/不支持）时去掉它，允许调用方重试一次。
func dropUnsupportedThinkingKwargs(err error, body map[string]any) bool {
	if err == nil || body == nil {
		return false
	}
	if _, ok := body[thinkingTemplateKwargsKey]; !ok {
		return false
	}
	msg := strings.ToLower(err.Error())
	if !strings.Contains(msg, thinkingTemplateKwargsKey) &&
		!strings.Contains(msg, "unknown") &&
		!strings.Contains(msg, "unsupported") &&
		!strings.Contains(msg, "extra") &&
		!strings.Contains(msg, "invalid") {
		return false
	}
	delete(body, thinkingTemplateKwargsKey)
	return true
}

func isEnvTruthyValue(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func encodeChatMessage(m Message) []map[string]any {
	if m.Role == "user" {
		var out []map[string]any
		for _, b := range m.Content {
			if b.Type == "tool_result" {
				out = append(out, map[string]any{
					"role":         "tool",
					"tool_call_id": b.ToolUseID,
					"content":      b.Content,
				})
				continue
			}
			if b.Type == "text" {
				if imgs := chatImageParts(b); len(imgs) > 0 {
					parts := make([]any, 0, 1+len(imgs))
					if strings.TrimSpace(b.Text) != "" {
						parts = append(parts, map[string]any{"type": "text", "text": b.Text})
					}
					parts = append(parts, imgs...)
					out = append(out, map[string]any{"role": "user", "content": parts})
					continue
				}
				// 对齐 TS translateAnthropicToChatMessages：每段 text 单独一条 user，content 用字符串。
				out = append(out, map[string]any{"role": "user", "content": b.Text})
			}
		}
		return out
	}
	var textParts []string
	var reasoningParts []string
	var calls []map[string]any
	for _, b := range m.Content {
		switch b.Type {
		case "text":
			textParts = append(textParts, b.Text)
		case "thinking":
			// DeepSeek 等 thinking 模式要求把上一轮的推理原样回传，否则 400
			// 「The `reasoning_content` in the thinking mode must be passed back to the API.」
			reasoningParts = append(reasoningParts, b.Text)
		case "tool_use":
			// 空 id / 重复 id 都会让网关报 insufficient tool messages。
			if b.ID == "" {
				continue
			}
			dup := false
			for _, c := range calls {
				if id, _ := c["id"].(string); id == b.ID {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			args, _ := json.Marshal(b.Input)
			if args == nil {
				args = []byte("{}")
			}
			calls = append(calls, map[string]any{
				"id":   b.ID,
				"type": "function",
				"function": map[string]any{
					"name":      b.Name,
					"arguments": string(args),
				},
			})
		}
	}
	text := strings.Join(textParts, "\n")
	row := map[string]any{"role": "assistant"}
	if text != "" {
		row["content"] = text
	} else {
		// 部分兼容网关对 content:null 会 500（10183）；空字符串与有 tool_calls 时均可。
		row["content"] = ""
	}
	if reasoning := strings.Join(reasoningParts, "\n"); reasoning != "" {
		row["reasoning_content"] = reasoning
	}
	if len(calls) > 0 {
		row["tool_calls"] = calls
	}
	return []map[string]any{row}
}

func encodeResponses(model string, req StreamRequest) map[string]any {
	prev := strings.TrimSpace(req.PreviousResponseID)
	input := make([]any, 0, len(req.Messages)+1)
	// 会话链续写：不再重放 system；instructions 走顶层字段。
	if prev == "" && req.System != "" {
		input = append(input, map[string]any{"role": "system", "content": req.System})
	}
	for _, m := range req.Messages {
		input = append(input, encodeResponseItems(m)...)
	}
	body := map[string]any{
		"model":             model,
		"input":             input,
		"stream":            true,
		"max_output_tokens": maxTokensOr(req.MaxTokens, DefaultMaxTokens),
	}
	if prev != "" {
		body["previous_response_id"] = prev
	}
	if inst := strings.TrimSpace(req.Instructions); inst != "" {
		body["instructions"] = inst
	} else if prev != "" && strings.TrimSpace(req.System) != "" {
		body["instructions"] = req.System
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			schema := t.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{
				"type":        "function",
				"name":        t.Name,
				"description": t.Description,
				"parameters":  schema,
			})
		}
		body["tools"] = tools
		body["tool_choice"] = "auto"
	}
	return body
}

func encodeResponseItems(m Message) []any {
	var out []any
	if m.Role == "user" {
		var texts []map[string]any
		var imageParts []any
		for _, b := range m.Content {
			if b.Type == "tool_result" {
				out = append(out, map[string]any{
					"type":    "function_call_output",
					"call_id": b.ToolUseID,
					"output":  openaiToolResultOutput(b),
				})
				continue
			}
			if b.Type == "text" {
				if strings.TrimSpace(b.Text) != "" {
					texts = append(texts, map[string]any{"type": "input_text", "text": b.Text})
				}
				imageParts = append(imageParts, responseImageParts(b)...)
			}
		}
		if len(imageParts) > 0 {
			parts := make([]any, 0, len(texts)+len(imageParts))
			for _, t := range texts {
				parts = append(parts, t)
			}
			parts = append(parts, imageParts...)
			out = append(out, map[string]any{"role": "user", "content": parts})
			return out
		}
		if len(texts) == 1 {
			out = append(out, map[string]any{"role": "user", "content": texts[0]["text"]})
		} else if len(texts) > 1 {
			out = append(out, map[string]any{"role": "user", "content": texts})
		}
		return out
	}
	for _, b := range m.Content {
		switch b.Type {
		case "text":
			out = append(out, map[string]any{
				"type":   "message",
				"role":   "assistant",
				"status": "completed",
				"content": []any{
					map[string]any{"type": "output_text", "text": b.Text, "annotations": []any{}},
				},
			})
		case "tool_use":
			args, _ := json.Marshal(b.Input)
			if args == nil {
				args = []byte("{}")
			}
			out = append(out, map[string]any{
				"type":      "function_call",
				"call_id":   b.ID,
				"name":      b.Name,
				"arguments": string(args),
			})
		}
	}
	return out
}

func openaiToolResultOutput(b Block) any {
	if len(b.Images) == 0 {
		return b.Content
	}
	parts := make([]any, 0, 1+len(b.Images))
	if strings.TrimSpace(b.Content) != "" {
		parts = append(parts, map[string]any{"type": "input_text", "text": b.Content})
	}
	for _, img := range b.Images {
		mime := strings.TrimSpace(img.MIME)
		if mime == "" {
			mime = "image/jpeg"
		}
		if strings.TrimSpace(img.Base64) == "" {
			continue
		}
		parts = append(parts, map[string]any{
			"type":      "input_image",
			"image_url": "data:" + mime + ";base64," + img.Base64,
		})
	}
	if len(parts) == 0 {
		return b.Content
	}
	return parts
}

// responseImageParts 返回 Responses API 的 input_image parts。
func responseImageParts(b Block) []any {
	if len(b.Images) == 0 {
		return nil
	}
	parts := make([]any, 0, len(b.Images))
	for _, img := range b.Images {
		mime := strings.TrimSpace(img.MIME)
		if mime == "" {
			mime = "image/png"
		}
		if strings.TrimSpace(img.Base64) == "" {
			continue
		}
		parts = append(parts, map[string]any{
			"type":      "input_image",
			"image_url": "data:" + mime + ";base64," + img.Base64,
		})
	}
	return parts
}

// chatImageParts 返回 Chat Completions 的 image_url parts（不含引导文案），
// 多条 tool 截图合并进一条 user 多模态消息。
func chatImageParts(b Block) []any {
	if len(b.Images) == 0 {
		return nil
	}
	parts := make([]any, 0, len(b.Images))
	for _, img := range b.Images {
		mime := strings.TrimSpace(img.MIME)
		if mime == "" {
			mime = "image/png"
		}
		if strings.TrimSpace(img.Base64) == "" {
			continue
		}
		parts = append(parts, map[string]any{
			"type": "image_url",
			"image_url": map[string]any{
				"url": "data:" + mime + ";base64," + img.Base64,
			},
		})
	}
	return parts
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
