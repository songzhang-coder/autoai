package session

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"autoai/agent/internal/common/store"
	"autoai/agent/internal/common/wsx"
)

// ResolveSessionUsage 从最近回合边界解析会话累计 token 与耗时。
// 权威统计来自 turn.terminal / session.meta；未命中则空，不再扫全量事件。
func ResolveSessionUsage(ctx context.Context, history *store.SessionHistory, agentID, sessionID string) (map[string]any, error) {
	if history == nil {
		return nil, errors.New("session history is not initialized")
	}
	agentID = strings.TrimSpace(agentID)
	sessionID = strings.TrimSpace(sessionID)
	if agentID == "" || sessionID == "" {
		return nil, nil
	}
	// 最近几个回合边界就带着累计用量，命中即可返回，不必展开整份历史。
	recent, err := history.RecentTurnBoundaryEnvelopes(ctx, agentID, sessionID, recentBoundaryUsageWindow)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, err
	}
	if usage := latestTurnBoundarySessionUsage(recent); usage != nil {
		return usage, nil
	}
	// 附着与冷启动并行调用本函数：未命中回合边界用量时直接空返回，
	// 避免为统计面板去扫大会话全量事件（可达十余秒、数百 MB）。
	return nil, nil
}

// recentBoundaryUsageWindow 统计用量时回看的回合边界条数：turn.terminal / session.meta 都很小。
const recentBoundaryUsageWindow = 20

func latestTurnBoundarySessionUsage(envelopes []wsx.Envelope) map[string]any {
	for i := len(envelopes) - 1; i >= 0; i-- {
		envelope := envelopes[i]
		if envelope.Type != "turn.terminal" && envelope.Type != "session.meta" {
			continue
		}
		data, ok := envelope.Data.(map[string]any)
		if !ok {
			continue
		}
		raw, ok := data["sessionUsage"].(map[string]any)
		if !ok || raw == nil {
			continue
		}
		usage := normalizeSessionUsage(raw)
		if usage == nil {
			continue
		}
		if !sessionUsageHasSignal(usage) {
			continue
		}
		return usage
	}
	return nil
}

func sessionUsageHasSignal(usage map[string]any) bool {
	total, okTotal := usageNumberFromAny(usage["totalTokens"])
	active, okActive := usageNumberFromAny(usage["activeDurationMs"])
	return (okTotal && total > 0) || (okActive && active > 0)
}

type usageSnapshot struct {
	inputTokens         int
	outputTokens        int
	cacheReadTokens     int
	cacheCreationTokens int
}

func (s usageSnapshot) totalTokens() int {
	return s.inputTokens + s.outputTokens + s.cacheReadTokens + s.cacheCreationTokens
}

// computeSessionUsageFromEnvelopes 扫描 item.completed，按 assistant message.id 保留最大 usage。
// 重建后的最终消息在 thinking 阶段可能 usage 为 0，不能单靠 RebuildSessionMessages 汇总。
func computeSessionUsageFromEnvelopes(envelopes []wsx.Envelope) map[string]any {
	bestByResponseID := map[string]usageSnapshot{}
	var withoutID []usageSnapshot

	for _, envelope := range envelopes {
		if envelope.Type != "item.completed" && envelope.Type != "conversation.delta" {
			continue
		}
		data, ok := envelope.Data.(map[string]any)
		if !ok {
			continue
		}
		message, ok := data["message"].(map[string]any)
		if !ok || usageStringFromAny(message["type"]) != "assistant" {
			continue
		}
		body, _ := message["message"].(map[string]any)
		if body == nil || usageStringFromAny(body["model"]) == "<synthetic>" {
			continue
		}
		usage, _ := body["usage"].(map[string]any)
		if usage == nil {
			continue
		}
		snap := usageSnapshot{
			inputTokens:         usageIntFromAny(usage["input_tokens"]),
			outputTokens:        usageIntFromAny(usage["output_tokens"]),
			cacheReadTokens:     usageIntFromAny(usage["cache_read_input_tokens"]),
			cacheCreationTokens: usageIntFromAny(usage["cache_creation_input_tokens"]),
		}
		if snap.totalTokens() <= 0 {
			continue
		}
		responseID := usageStringFromAny(body["id"])
		if responseID == "" {
			withoutID = append(withoutID, snap)
			continue
		}
		prev, seen := bestByResponseID[responseID]
		if !seen || prev.totalTokens() < snap.totalTokens() {
			bestByResponseID[responseID] = snap
		}
	}

	inputTokens := 0
	outputTokens := 0
	cacheReadTokens := 0
	cacheCreationTokens := 0
	accumulate := func(snap usageSnapshot) {
		inputTokens += snap.inputTokens
		outputTokens += snap.outputTokens
		cacheReadTokens += snap.cacheReadTokens
		cacheCreationTokens += snap.cacheCreationTokens
	}
	for _, snap := range bestByResponseID {
		accumulate(snap)
	}
	for _, snap := range withoutID {
		accumulate(snap)
	}
	totalTokens := inputTokens + outputTokens + cacheReadTokens + cacheCreationTokens
	if totalTokens <= 0 {
		return nil
	}
	return map[string]any{
		"totalTokens":         totalTokens,
		"inputTokens":         inputTokens,
		"outputTokens":        outputTokens,
		"cacheReadTokens":     cacheReadTokens,
		"cacheCreationTokens": cacheCreationTokens,
		"activeDurationMs":    0,
		"apiDurationMs":       0,
		"toolDurationMs":      0,
	}
}

func computeSessionUsageFromMessages(messages []map[string]any) map[string]any {
	seenResponseIDs := map[string]struct{}{}
	inputTokens := 0
	outputTokens := 0
	cacheReadTokens := 0
	cacheCreationTokens := 0

	for _, message := range messages {
		if usageStringFromAny(message["type"]) != "assistant" {
			continue
		}
		body, _ := message["message"].(map[string]any)
		if body == nil {
			continue
		}
		if usageStringFromAny(body["model"]) == "<synthetic>" {
			continue
		}
		usage, _ := body["usage"].(map[string]any)
		if usage == nil {
			continue
		}
		responseID := usageStringFromAny(body["id"])
		if responseID != "" {
			if _, seen := seenResponseIDs[responseID]; seen {
				continue
			}
			seenResponseIDs[responseID] = struct{}{}
		}
		inputTokens += usageIntFromAny(usage["input_tokens"])
		outputTokens += usageIntFromAny(usage["output_tokens"])
		cacheReadTokens += usageIntFromAny(usage["cache_read_input_tokens"])
		cacheCreationTokens += usageIntFromAny(usage["cache_creation_input_tokens"])
	}

	totalTokens := inputTokens + outputTokens + cacheReadTokens + cacheCreationTokens
	if totalTokens <= 0 {
		return nil
	}
	return map[string]any{
		"totalTokens":         totalTokens,
		"inputTokens":         inputTokens,
		"outputTokens":        outputTokens,
		"cacheReadTokens":     cacheReadTokens,
		"cacheCreationTokens": cacheCreationTokens,
		"activeDurationMs":    0,
		"apiDurationMs":       0,
		"toolDurationMs":      0,
	}
}

func normalizeSessionUsage(raw map[string]any) map[string]any {
	inputTokens, okInput := usageNumberFromAny(raw["inputTokens"])
	outputTokens, okOutput := usageNumberFromAny(raw["outputTokens"])
	cacheReadTokens, okCacheRead := usageNumberFromAny(raw["cacheReadTokens"])
	cacheCreationTokens, okCacheCreation := usageNumberFromAny(raw["cacheCreationTokens"])
	totalTokens, okTotal := usageNumberFromAny(raw["totalTokens"])
	activeDurationMs, okActive := usageNumberFromAny(raw["activeDurationMs"])
	if !okInput || !okOutput || !okCacheRead || !okCacheCreation || !okTotal || !okActive {
		return nil
	}
	apiDurationMs, _ := usageNumberFromAny(raw["apiDurationMs"])
	toolDurationMs, _ := usageNumberFromAny(raw["toolDurationMs"])
	return map[string]any{
		"totalTokens":         maxUsageInt(totalTokens, 0),
		"inputTokens":         maxUsageInt(inputTokens, 0),
		"outputTokens":        maxUsageInt(outputTokens, 0),
		"cacheReadTokens":     maxUsageInt(cacheReadTokens, 0),
		"cacheCreationTokens": maxUsageInt(cacheCreationTokens, 0),
		"activeDurationMs":    maxUsageInt(activeDurationMs, 0),
		"apiDurationMs":       maxUsageInt(apiDurationMs, 0),
		"toolDurationMs":      maxUsageInt(toolDurationMs, 0),
	}
}

func usageStringFromAny(value any) string {
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	return ""
}

func usageIntFromAny(value any) int {
	number, ok := usageNumberFromAny(value)
	if !ok {
		return 0
	}
	return maxUsageInt(number, 0)
}

func usageNumberFromAny(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		return int(typed), true
	case int:
		return typed, true
	case int64:
		return int(typed), true
	default:
		return 0, false
	}
}

func maxUsageInt(value, floor int) int {
	if value < floor {
		return floor
	}
	return value
}
