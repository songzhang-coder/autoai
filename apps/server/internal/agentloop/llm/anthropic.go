package llm

import (
	"context"
	"encoding/json"
	"io"
	"strings"

	"autoai/agent/internal/llmenv"
)

// AnthropicStreamer 调用 Anthropic Messages SSE。
type AnthropicStreamer struct {
	Config Config
}

func (s AnthropicStreamer) Stream(ctx context.Context, req StreamRequest) (<-chan StreamEvent, error) {
	url := llmenv.ResolveAnthropicMessagesURL(s.Config.BaseURL)
	if url == "" {
		return nil, errMissingBaseURL
	}
	model := req.Model
	if model == "" {
		model = s.Config.Model
	}
	body := map[string]any{
		"model":      model,
		"max_tokens": maxTokensOr(req.MaxTokens, DefaultMaxTokens),
		"stream":     true,
		"messages":   encodeAnthropicMessages(req.Messages),
	}
	if req.System != "" {
		body["system"] = req.System
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			schema := t.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{
				"name":         t.Name,
				"description":  t.Description,
				"input_schema": schema,
			})
		}
		body["tools"] = tools
	}
	ch := make(chan StreamEvent, 32)
	go func() {
		defer close(ch)
		rc, err := doStreamPOST(ctx, url, authHeaders(s.Config, true), body)
		if err != nil {
			emitErr(ch, err)
			return
		}
		defer rc.Close()
		if err := readSSE(ctx, rc, func(eventType string, data []byte) error {
			return dispatchAnthropicEvent(ch, eventType, data)
		}); err != nil && err != io.EOF {
			emitErr(ch, err)
		}
	}()
	return ch, nil
}

func dispatchAnthropicEvent(ch chan StreamEvent, eventType string, data []byte) error {
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil
	}
	typ := eventType
	if typ == "" {
		typ, _ = payload["type"].(string)
	}
	switch typ {
	case "content_block_start":
		block, _ := payload["content_block"].(map[string]any)
		if block == nil {
			return nil
		}
		switch stringFromAny(block["type"]) {
		case "tool_use":
			ch <- StreamEvent{
				Kind:     "tool_start",
				ToolID:   stringFromAny(block["id"]),
				ToolName: stringFromAny(block["name"]),
			}
		case "thinking":
			ch <- StreamEvent{Kind: "thinking_delta", Text: rawStringFromAny(block["thinking"])}
		case "text":
			if t := rawStringFromAny(block["text"]); t != "" {
				ch <- StreamEvent{Kind: "text_delta", Text: t}
			}
		}
	case "content_block_delta":
		delta, _ := payload["delta"].(map[string]any)
		if delta == nil {
			return nil
		}
		switch stringFromAny(delta["type"]) {
		case "text_delta":
			ch <- StreamEvent{Kind: "text_delta", Text: rawStringFromAny(delta["text"])}
		case "thinking_delta":
			ch <- StreamEvent{Kind: "thinking_delta", Text: rawStringFromAny(delta["thinking"])}
		case "input_json_delta":
			ch <- StreamEvent{Kind: "tool_delta", PartialJSON: rawStringFromAny(delta["partial_json"])}
		}
	case "content_block_stop":
		ch <- StreamEvent{Kind: "tool_stop"}
	case "message_delta":
		delta, _ := payload["delta"].(map[string]any)
		usage, _ := payload["usage"].(map[string]any)
		ev := StreamEvent{Kind: "usage"}
		if delta != nil {
			ev.StopReason = stringFromAny(delta["stop_reason"])
		}
		if usage != nil {
			ev.Usage = Usage{
				InputTokens:  intFromAny(usage["input_tokens"]),
				OutputTokens: intFromAny(usage["output_tokens"]),
			}
			if ev.StopReason != "" {
				ev.Kind = "stop"
			}
		}
		if ev.StopReason != "" {
			ev.Kind = "stop"
		}
		ch <- ev
	case "message_stop":
		ch <- StreamEvent{Kind: "stop"}
	case "error":
		errObj, _ := payload["error"].(map[string]any)
		msg := stringFromAny(payload["message"])
		if errObj != nil && stringFromAny(errObj["message"]) != "" {
			msg = stringFromAny(errObj["message"])
		}
		if msg == "" {
			msg = "anthropic stream error"
		}
		ch <- StreamEvent{Kind: "error", Err: errMissing(msg)}
	}
	return nil
}

func encodeAnthropicMessages(msgs []Message) []map[string]any {
	out := make([]map[string]any, 0, len(msgs))
	for _, m := range msgs {
		content := make([]any, 0, len(m.Content))
		for _, b := range m.Content {
			switch b.Type {
			case "text":
				if strings.TrimSpace(b.Text) != "" || len(b.Images) == 0 {
					content = append(content, map[string]any{"type": "text", "text": b.Text})
				}
				for _, img := range b.Images {
					mime := strings.TrimSpace(img.MIME)
					if mime == "" {
						mime = "image/png"
					}
					if strings.TrimSpace(img.Base64) == "" {
						continue
					}
					content = append(content, map[string]any{
						"type": "image",
						"source": map[string]any{
							"type":       "base64",
							"media_type": mime,
							"data":       img.Base64,
						},
					})
				}
			case "tool_use":
				input := b.Input
				if input == nil {
					input = map[string]any{}
				}
				content = append(content, map[string]any{
					"type":  "tool_use",
					"id":    b.ID,
					"name":  b.Name,
					"input": input,
				})
			case "tool_result":
				row := map[string]any{
					"type":        "tool_result",
					"tool_use_id": b.ToolUseID,
					"content":     anthropicToolResultContent(b),
				}
				if b.IsError {
					row["is_error"] = true
				}
				content = append(content, row)
			case "thinking":
				content = append(content, map[string]any{"type": "thinking", "thinking": b.Text})
			}
		}
		out = append(out, map[string]any{"role": m.Role, "content": content})
	}
	return out
}

func anthropicToolResultContent(b Block) any {
	if len(b.Images) == 0 {
		return b.Content
	}
	parts := make([]any, 0, 1+len(b.Images))
	if strings.TrimSpace(b.Content) != "" {
		parts = append(parts, map[string]any{"type": "text", "text": b.Content})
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
			"type": "image",
			"source": map[string]any{
				"type":       "base64",
				"media_type": mime,
				"data":       img.Base64,
			},
		})
	}
	if len(parts) == 0 {
		return b.Content
	}
	return parts
}
