package channel

import (
	"strings"

	"autoai/agent/internal/agentloop"
	"autoai/agent/internal/runner"
)

// rebaseContextUsageTotal 用新总量刷新已有完整分项：非 Conversation 保持，差额写回 Conversation。
func rebaseContextUsageTotal(existing, incoming map[string]any) map[string]any {
	if existing == nil || incoming == nil {
		return nil
	}
	if agentloop.ContextUsageConversationOnly(existing) {
		return nil
	}
	total := intFromUsageMap(incoming["totalTokens"])
	if total <= 0 {
		total = intFromUsageMap(existing["totalTokens"])
	}
	rawMax := intFromUsageMap(incoming["rawMaxTokens"])
	if rawMax <= 0 {
		rawMax = intFromUsageMap(existing["rawMaxTokens"])
	}
	rawCats, _ := existing["categories"].([]any)
	if len(rawCats) == 0 {
		return nil
	}
	kept := make([]any, 0, len(rawCats))
	other := 0
	for _, item := range rawCats {
		cat, ok := item.(map[string]any)
		if !ok || cat == nil {
			continue
		}
		id := strings.ToLower(strings.TrimSpace(stringFromUsageMap(cat["id"])))
		name := strings.ToLower(strings.TrimSpace(stringFromUsageMap(cat["name"])))
		if id == "conversation" || name == "conversation" {
			continue
		}
		tokens := intFromUsageMap(cat["tokens"])
		if tokens <= 0 {
			continue
		}
		other += tokens
		kept = append(kept, cat)
	}
	if len(kept) == 0 {
		return nil
	}
	residual := total - other
	if residual < 0 {
		residual = 0
	}
	if residual > 0 {
		kept = append(kept, map[string]any{
			"id":     "conversation",
			"name":   "Conversation",
			"tokens": residual,
			"color":  "rgb(248,113,113)",
		})
	}
	percentage := 0.0
	if rawMax > 0 && total > 0 {
		percentage = float64(int(float64(total)/float64(rawMax)*1000+0.5)) / 10
	}
	return map[string]any{
		"totalTokens":  total,
		"rawMaxTokens": rawMax,
		"percentage":   percentage,
		"categories":   kept,
	}
}

func intFromUsageMap(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		return 0
	}
}

func stringFromUsageMap(v any) string {
	s, _ := v.(string)
	return s
}

func acpTranscriptMessage(role, text string) map[string]any {
	return map[string]any{
		"type": role,
		"message": map[string]any{
			"role":    role,
			"content": []any{map[string]any{"type": "text", "text": text}},
		},
	}
}

func acpUserPromptMessage(text string) map[string]any {
	return acpTranscriptMessage("user", text)
}

// snapshotDisplayNextIndex 展示时间线续写下标：优先 Snapshot.NextIndex（含缺口槽位），否则消息条数。
func snapshotDisplayNextIndex(snap runner.RuntimeConfigSnapshot) int {
	if snap.NextIndex > 0 {
		return snap.NextIndex
	}
	return len(snap.Messages)
}

// emptyTurnTerminalToFailed 无任何工作的空 resolved 收口改为 failed(empty_output)，保留用量/定时标记。
func emptyTurnTerminalToFailed(data map[string]any, sawWork bool) map[string]any {
	status := stringValue(data["status"], "")
	resultText := stringValue(data["resultText"], "")
	if status == "resolved" && resultText == "" && !sawWork {
		out := map[string]any{
			"status": "failed",
			"reason": "empty_output",
		}
		for _, key := range []string{"sessionUsage", "scheduledTrigger"} {
			if value, ok := data[key]; ok {
				out[key] = value
			}
		}
		return out
	}
	return data
}
