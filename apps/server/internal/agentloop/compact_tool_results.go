package agentloop

import (
	"math"
	"strings"

	"autoai/agent/internal/agentloop/llm"
)

const sealedToolResultMsg = "Tool call did not complete; no result was recorded."

// sealMissingToolResults 在会话消息层补齐「有 tool_use、无 tool_result」的缺口。
// 业务逻辑：部署重启 / 用户改口打断时，tool_use 已落库但 failOpenTools 没跑完，
// 历史里会留下悬空 tool_call；下一轮用户话会直接跟在后面。出站 coalesce 能挡 400，
// 这里先把缺口写回内存，避免同进程内其它读 messages 的路径再踩一次。
func sealMissingToolResults(in []Message, reason string) []Message {
	if reason == "" {
		reason = sealedToolResultMsg
	}
	out := make([]Message, 0, len(in)+4)
	for i := 0; i < len(in); {
		msg := in[i]
		if !isAssistantMessage(msg) {
			out = append(out, msg)
			i++
			continue
		}
		pending := map[string]struct{}{}
		var order []string
		for i < len(in) && isAssistantMessage(in[i]) {
			out = append(out, in[i])
			for _, b := range in[i].Message.Content {
				if b.Type != "tool_use" || b.ID == "" {
					continue
				}
				if _, ok := pending[b.ID]; ok {
					continue
				}
				pending[b.ID] = struct{}{}
				order = append(order, b.ID)
			}
			i++
		}
		for i < len(in) && messageHasToolResult(in[i]) {
			for _, b := range in[i].Message.Content {
				if b.Type == "tool_result" && b.ToolUseID != "" {
					delete(pending, b.ToolUseID)
				}
			}
			out = append(out, in[i])
			i++
		}
		for _, id := range order {
			if _, ok := pending[id]; !ok {
				continue
			}
			out = append(out, newToolResultMessage(id, reason, true, nil, 0))
			delete(pending, id)
		}
	}
	return out
}

func isAssistantMessage(m Message) bool {
	if m.Message.Role == "assistant" {
		return true
	}
	return m.Type == "assistant"
}

func messageHasToolResult(m Message) bool {
	for _, b := range m.Message.Content {
		if b.Type == "tool_result" {
			return true
		}
	}
	return false
}

// dedupeToolUseBlocks 同一 assistant 里按 id 去重 tool_use，保留首次出现。
func dedupeToolUseBlocks(in []llm.Block) []llm.Block {
	seen := map[string]struct{}{}
	out := make([]llm.Block, 0, len(in))
	for _, b := range in {
		if b.Type == "tool_use" {
			if b.ID == "" {
				continue
			}
			if _, ok := seen[b.ID]; ok {
				continue
			}
			seen[b.ID] = struct{}{}
		}
		out = append(out, b)
	}
	return out
}

// filterToolResults 只保留属于本轮 pending tool_use 的 result 块。
func filterToolResults(m llm.Message, pending map[string]struct{}) llm.Message {
	out := llm.Message{Role: m.Role}
	for _, b := range m.Content {
		if b.Type != "tool_result" {
			continue
		}
		if _, ok := pending[b.ToolUseID]; !ok {
			continue
		}
		out.Content = append(out.Content, b)
	}
	return out
}

func toolUseIDs(m llm.Message) map[string]struct{} {
	out := map[string]struct{}{}
	for _, b := range m.Content {
		if b.Type == "tool_use" && b.ID != "" {
			out[b.ID] = struct{}{}
		}
	}
	return out
}

func toolResultIDs(m llm.Message) []string {
	var out []string
	for _, b := range m.Content {
		if b.Type == "tool_result" && b.ToolUseID != "" {
			out = append(out, b.ToolUseID)
		}
	}
	return out
}

func hasToolResult(m llm.Message) bool {
	for _, b := range m.Content {
		if b.Type == "tool_result" {
			return true
		}
	}
	return false
}

// missingToolResultIDs 按原顺序返回没有结果的 tool_use id，保证补出来的 tool 消息顺序稳定。
func missingToolResultIDs(m llm.Message, pending map[string]struct{}) []string {
	var out []string
	seen := map[string]struct{}{}
	for _, b := range m.Content {
		if b.Type != "tool_use" || b.ID == "" {
			continue
		}
		if _, ok := pending[b.ID]; !ok {
			continue
		}
		if _, dup := seen[b.ID]; dup {
			continue
		}
		seen[b.ID] = struct{}{}
		out = append(out, b.ID)
	}
	return out
}

func groupMessagesByAPIRound(messages []Message) [][]Message {
	var groups [][]Message
	var current []Message
	lastRound := ""
	for _, msg := range messages {
		round := msg.RoundID
		if round == "" {
			round = msg.UUID
		}
		if msg.Type == "assistant" && round != lastRound && len(current) > 0 {
			groups = append(groups, current)
			current = []Message{msg}
		} else {
			current = append(current, msg)
		}
		if msg.Type == "assistant" {
			lastRound = round
		}
	}
	if len(current) > 0 {
		groups = append(groups, current)
	}
	return groups
}

func truncateHeadForPTLRetry(messages []Message) []Message {
	input := messages
	if len(input) > 0 && input[0].Type == "user" && strings.TrimSpace(input[0].text()) == ptlRetryMarker {
		input = input[1:]
	}
	groups := groupMessagesByAPIRound(input)
	if len(groups) < 2 {
		return nil
	}
	dropCount := int(math.Max(1, math.Floor(float64(len(groups))*0.2)))
	if dropCount > len(groups)-1 {
		dropCount = len(groups) - 1
	}
	if dropCount < 1 {
		return nil
	}
	var sliced []Message
	for _, g := range groups[dropCount:] {
		sliced = append(sliced, g...)
	}
	if len(sliced) > 0 && sliced[0].Type == "assistant" {
		marker := newUserTextMessage(ptlRetryMarker)
		return append([]Message{marker}, sliced...)
	}
	return sliced
}
