package channel

import (
	"encoding/json"
	"math"
	"strings"
	"unicode/utf8"

	"autoai/agent/internal/kernel"
)

// seedACPUsageStateLocked 用 DB sessionUsage 初始化内存累计（调用方已持锁）。
func seedACPUsageStateLocked(st *acpSessionUsageState, seed map[string]any) {
	if st == nil || seed == nil {
		return
	}
	st.inputTokens = intFromUsageAny(seed["inputTokens"])
	st.outputTokens = intFromUsageAny(seed["outputTokens"])
	if st.inputTokens == 0 && st.outputTokens == 0 {
		total := intFromUsageAny(seed["totalTokens"])
		if total > 0 {
			st.outputTokens = total
		}
	}
	st.activeDurationMs = intFromUsageAny(seed["activeDurationMs"])
	st.apiDurationMs = intFromUsageAny(seed["apiDurationMs"])
	st.toolDurationMs = intFromUsageAny(seed["toolDurationMs"])
	st.settledTokens = st.inputTokens + st.outputTokens
	if _, ok := seed["contextUsedTokens"]; ok {
		st.contextUsedTokens = intFromUsageAny(seed["contextUsedTokens"])
		return
	}
	// 无落库占用时从 0 起算：累计流入 ≠ 占用，不拿流入量冒充。
	st.contextUsedTokens = 0
}

// settleACPContextUsageLocked 把本轮新增流入记入当前占用（调用方已持锁）。
// 占用回落只由 resetACPContextUsage（真压）完成。
func settleACPContextUsageLocked(st *acpSessionUsageState) {
	if st == nil {
		return
	}
	total := st.inputTokens + st.outputTokens
	delta := total - st.settledTokens
	st.settledTokens = total
	if delta < 0 {
		delta = 0
	}
	st.contextUsedTokens += delta
}

func intFromUsageAny(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	default:
		return 0
	}
}

// acpOutputLineCount 估算输出尾行数，供工具行进度展示。
func acpOutputLineCount(text string) int {
	text = strings.TrimRight(text, "\n")
	if strings.TrimSpace(text) == "" {
		return 0
	}
	return strings.Count(text, "\n") + 1
}

// snapshotACPSessionUsage 生成前端 / 落库所需的 sessionUsage 全字段快照。
func snapshotACPSessionUsage(st *acpSessionUsageState) map[string]any {
	if st == nil {
		return nil
	}
	total := st.inputTokens + st.outputTokens
	if total <= 0 && st.activeDurationMs <= 0 {
		return nil
	}
	return map[string]any{
		"totalTokens":         total,
		"inputTokens":         st.inputTokens,
		"outputTokens":        st.outputTokens,
		"cacheReadTokens":     0,
		"cacheCreationTokens": 0,
		"activeDurationMs":    st.activeDurationMs,
		"apiDurationMs":       st.apiDurationMs,
		"toolDurationMs":      st.toolDurationMs,
		"contextUsedTokens":   st.contextUsedTokens,
	}
}

// acpContextUsageFromState 用当前占用与产品压缩上限生成 contextUsage。
func acpContextUsageFromState(st *acpSessionUsageState) map[string]any {
	if st == nil {
		return nil
	}
	used := st.contextUsedTokens
	if used <= 0 {
		return nil
	}
	window := kernel.BotCompactTokens
	if window <= 0 {
		return nil
	}
	percentage := math.Round((float64(used)/float64(window))*1000) / 10
	if percentage < 0 {
		percentage = 0
	}
	return map[string]any{
		"totalTokens":  used,
		"rawMaxTokens": window,
		"percentage":   percentage,
		// Cursor ACP 无细分类，整段占用记为 Conversation；用 []any 与 JSON 回放口径一致。
		"categories": acpConversationCategories(used),
	}
}

// acpConversationCategories 生成 Cursor ACP 的 Context 分项（单桶 Conversation）。
func acpConversationCategories(tokens int) []any {
	if tokens < 0 {
		tokens = 0
	}
	return []any{
		map[string]any{
			"name":   "Conversation",
			"tokens": tokens,
			"color":  "rgb(234,88,12)",
		},
	}
}

// estimateACPTokens 用 rune 数 / 4 估算 token（与仓内 classifierChars/4 一致）。
func estimateACPTokens(text string) int {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	n := utf8.RuneCountInString(text)
	return (n + 3) / 4
}

// estimateACPTokensAny 将任意 JSON 可序列化值估算为 token。
func estimateACPTokensAny(value any) int {
	if value == nil {
		return 0
	}
	switch typed := value.(type) {
	case string:
		return estimateACPTokens(typed)
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return 0
		}
		return estimateACPTokens(string(encoded))
	}
}
