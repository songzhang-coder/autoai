package channel

import (
	"context"
	"time"

	"autoai/agent/internal/agentloop/stream"
)

// turnStreamState 本 session 当前 turn 的流式/翻译态。
// 与 sessionRuntime（UI phase）、promptCancels（in-flight）并列；clearTurnStream 一次清干净。
type turnStreamState struct {
	HadConversationDelta bool
	TerminalEmitted      bool

	// ACP 翻译槽位（随 turn 重置；NextIndex / SessionUsage 跨 turn 保留在 Manager 根 map）。
	AssistantBuf     string
	ThoughtBuf       string
	AssistantStarted bool
	AssistantSlot    int
	AssistantItemID  string
	// TextCoalescer 合并 agent_message_chunk，与 AgentLoop 同款 150ms/换行规则。
	TextCoalescer      *stream.Coalescer
	UserEmitted        bool
	ToolUseSlot        map[string]int
	ToolResultSlot     map[string]int
	PromptStartedAt    time.Time
	ActiveTools        map[string]*acpActiveTool
	ToolTickerCancel   context.CancelFunc
	TurnToolDurationMs int
	// PromptModelTurns 本回合已开始的模型工具波次数（ActiveTools 从空到非空计 1）。
	PromptModelTurns int
	// MaxTurnsHit 本回合因 max_turns 熔断（如压缩失败）；finalize 时以 failed/max_turns 收口。
	MaxTurnsHit bool
	// CompactContinueHit 本回合满 MaxPromptTurns；收口后压缩并自动续跑。
	CompactContinueHit bool
	// CompactContinueArmed 本轮已判定要压缩续跑；prompt 工人收口后执行。
	CompactContinueArmed bool
	// TaskReportKind 长任务回报种类；空表示 ended，skip 表示不报。
	TaskReportKind string
	// PromptBeat 本轮开口 beat（空=用户开口；wake/resume 等为调度）。
	PromptBeat string
	// ChannelReplyOK 本轮已成功通过 Reply 对用户开口（channel.reply）。
	ChannelReplyOK bool
	// SteerReplayText 本轮已成功 Steer 进 Cursor 的用户纠正；回合被 sleep/取消掐死且模型未接手前，收口后重开一轮。
	SteerReplayText string
	// SteerSeenModel Steer 之后模型已开口或开跑新工具。
	SteerSeenModel bool
}

// turnState 返回（必要时创建）本 session 的 turn 流态；调用方须已持 m.mu。
func (m *Manager) turnState(sessionID string) *turnStreamState {
	sessionID = NormalizeSessionID(sessionID)
	if m == nil || sessionID == "" {
		return &turnStreamState{}
	}
	if m.turnStreams == nil {
		m.turnStreams = map[string]*turnStreamState{}
	}
	st := m.turnStreams[sessionID]
	if st == nil {
		st = &turnStreamState{}
		m.turnStreams[sessionID] = st
	}
	return st
}
