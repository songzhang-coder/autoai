package runner

import "autoai/agent/internal/kernel"

// PromptBlock 是投递给执行面的标准 ACP 内容块。
type PromptBlock map[string]any

// RuntimeConfigSnapshot 是 Go 生成并写入 DB 的不可变运行配置快照。
type RuntimeConfigSnapshot struct {
	// Spec 本轮运行时输入（插件、提示词、技能、MCP、环境、模型）。
	Spec kernel.RuntimeSpec
	// Messages 冷启动模型上下文：最后一个上下文检查点 + 其后的 main 展示记录。
	Messages []map[string]any
	// NextIndex 下一条 main 展示记录的下标（含缺口的真实槽位数）；0 时按 len(Messages)。
	NextIndex int
	// SessionUsage 为会话级累计用量快照（优先 turn.terminal），供冷启动 rehydrate。
	SessionUsage map[string]any
}

// TurnMeta 描述一次 turn 的调度来源，不承载配置。
type TurnMeta struct {
	ScheduledTrigger bool   `json:"scheduledTrigger,omitempty"`
	PendingPromptID  string `json:"pendingPromptId,omitempty"`
	Source           string `json:"source,omitempty"`
}

// TurnRequest 是发给执行面的单次 turn 请求。
type TurnRequest struct {
	SessionID string        `json:"sessionId"`
	Prompt    []PromptBlock `json:"prompt"`
	Meta      TurnMeta      `json:"meta,omitempty"`
}
