package kernel

import "math"

// CompactPolicy 会话压缩策略：普通会话与 bot 本尊不同；与 Cursor/AgentLoop 无关。
type CompactPolicy int

const (
	// CompactNormal 普通会话：按模型可用窗自动压，或用户 /compact。
	CompactNormal CompactPolicy = iota
	// CompactBot 助手本尊：wake 结束且占用达到 BotCompactTokens 时压。
	CompactBot
)

// DefaultModelContextWindow 普通会话未写 KeyContextWindow 时的回退窗。
// 实际窗口由 llm 服务商 contextWindow → syncModel 写入会话。
const DefaultModelContextWindow = 1_000_000

// ToolResultBudgetChars 发给模型的单条 tool_result 投影上限（runes）。
func ToolResultBudgetChars(p CompactPolicy) int {
	if p == CompactBot {
		return 25_000
	}
	return 50_000
}

// AutoCompactBufferTokens 自动压缩阈值相对天花板的缓冲。
func AutoCompactBufferTokens(p CompactPolicy) int {
	if p == CompactBot {
		return 25_000
	}
	return 13_000
}

// CompactTriggerTokens 策略触发门闩；0 表示不走 wake 门闩（普通会话）。
func CompactTriggerTokens(p CompactPolicy) int {
	if p == CompactBot {
		return BotCompactTokens
	}
	return 0
}

// CompactRawMaxTokens 占用圆环上限：bot 用本尊门闩，普通会话用模型窗。
func CompactRawMaxTokens(p CompactPolicy, modelWindow int) int {
	if p == CompactBot {
		return BotCompactTokens
	}
	if modelWindow <= 0 {
		return DefaultModelContextWindow
	}
	return modelWindow
}

// CompactAutoCeiling 调模型前自动压缩的天花板：不超过模型可用窗；bot 再与本尊门闩取小。
func CompactAutoCeiling(p CompactPolicy, modelWindow int) int {
	w := modelWindow
	if w <= 0 {
		w = DefaultModelContextWindow
	}
	if p == CompactBot && BotCompactTokens < w {
		return BotCompactTokens
	}
	return w
}

// RefreshContextUsageMax 把历史 contextUsage 的 rawMaxTokens / percentage 改成当前策略上限。
func RefreshContextUsageMax(usage any, p CompactPolicy, modelWindow int) any {
	row, ok := usage.(map[string]any)
	if !ok || row == nil {
		return usage
	}
	rawMax := CompactRawMaxTokens(p, modelWindow)
	if rawMax <= 0 {
		return usage
	}
	out := cloneContextUsageRow(row)
	out["rawMaxTokens"] = rawMax
	total := 0
	switch v := out["totalTokens"].(type) {
	case int:
		total = v
	case int64:
		total = int(v)
	case float64:
		total = int(v)
	}
	if total > 0 {
		pct := math.Round((float64(total)/float64(rawMax))*1000) / 10
		if pct < 0 {
			pct = 0
		}
		out["percentage"] = pct
	}
	return out
}

func cloneContextUsageRow(row map[string]any) map[string]any {
	out := make(map[string]any, len(row))
	for k, v := range row {
		out[k] = v
	}
	return out
}
