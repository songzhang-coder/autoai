package agentloop

import (
	"strings"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/agentloop/tools"
)

func messagesToLLM(messages []Message) []llm.Message {
	out := make([]llm.Message, 0, len(messages))
	for _, m := range messages {
		if m.Type == "system" {
			continue
		}
		// resume 空调度气泡只给 UI，不进模型。
		if m.Message.Role == "user" && userMessageEmptyForLLM(m) {
			continue
		}
		lm := llm.Message{Role: m.Message.Role}
		for _, b := range m.Message.Content {
			input := b.Input
			if b.Type == "tool_use" {
				input = tools.FlattenMCPEnvelope(input)
			}
			lb := llm.Block{
				Type: b.Type, Text: b.Text, ID: b.ID, Name: b.Name, Input: input,
				ToolUseID: b.ToolUseID, IsError: b.IsError,
			}
			if b.Type == "tool_result" {
				lb.Content = toolResultText(b)
			}
			if len(b.Images) > 0 {
				lb.Images = make([]llm.Image, 0, len(b.Images))
				for _, img := range b.Images {
					lb.Images = append(lb.Images, llm.Image{MIME: img.MIME, Base64: img.Base64})
				}
			}
			lm.Content = append(lm.Content, lb)
		}
		out = append(out, lm)
	}
	return coalesceToolRounds(out)
}

// userMessageEmptyForLLM 无文本、无图、无 tool_result 的 user，只作 UI 调度标识。
func userMessageEmptyForLLM(m Message) bool {
	if m.Message.Role != "user" {
		return false
	}
	for _, b := range m.Message.Content {
		switch b.Type {
		case "tool_result":
			return false
		case "text", "":
			if strings.TrimSpace(b.Text) != "" || len(b.Images) > 0 {
				return false
			}
		default:
			if len(b.Images) > 0 || strings.TrimSpace(b.Text) != "" || b.ToolUseID != "" {
				return false
			}
		}
	}
	return true
}

// coalesceToolRounds 把同一轮的 assistant 消息并回一条，并补齐 / 过滤 tool 结果。
//
// 前端/回放里一条 tool_use 占一个 tool_call 行（会话历史重建后就是多条 assistant 消息），
// 但 OpenAI / DeepSeek 要求：
//  1. 带 tool_calls 的 assistant 后面紧跟每个 id 的 tool 消息；
//  2. role=tool 必须紧跟在带 tool_calls 的 assistant 之后。
//
// 并行工具被中断或流式分片时，常见交错形态是：
//
//	tool_use A → tool_use B → result A →（新一轮 thinking/tool_use）→ result B
//
// 若把迟到的 result B 挂到下一轮 assistant 后，就会 400：
// "Messages with role 'tool' must be a response to a preceding message with 'tool_calls'"。
// 这里只收下属于本轮 pending 的 result；缺的补错误结果；对不上的孤儿直接丢弃。
func coalesceToolRounds(in []llm.Message) []llm.Message {
	out := make([]llm.Message, 0, len(in))
	for i := 0; i < len(in); {
		msg := in[i]
		if msg.Role != "assistant" {
			// 没有挂在 tool_calls 后的 tool 结果都是孤儿，发出去必 400。
			if hasToolResult(msg) {
				i++
				continue
			}
			out = append(out, msg)
			i++
			continue
		}
		merged := llm.Message{Role: "assistant"}
		for i < len(in) && in[i].Role == "assistant" {
			merged.Content = append(merged.Content, in[i].Content...)
			i++
		}
		// 同一 id 重复 tool_use 会让 API 看到 N 个 tool_calls 却只有 1 条 tool 回执。
		merged.Content = dedupeToolUseBlocks(merged.Content)
		out = append(out, merged)
		pending := toolUseIDs(merged)
		if len(pending) == 0 {
			continue
		}
		for i < len(in) && hasToolResult(in[i]) {
			kept := filterToolResults(in[i], pending)
			for _, id := range toolResultIDs(kept) {
				delete(pending, id)
			}
			if len(kept.Content) > 0 {
				out = append(out, kept)
			}
			i++
			if len(pending) == 0 {
				break
			}
		}
		for _, id := range missingToolResultIDs(merged, pending) {
			out = append(out, llm.Message{
				Role: "user",
				Content: []llm.Block{{
					Type:      "tool_result",
					ToolUseID: id,
					Content:   sealedToolResultMsg,
					IsError:   true,
				}},
			})
		}
	}
	return out
}
