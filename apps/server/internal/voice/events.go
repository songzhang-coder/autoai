package voice

// v4 控制面事件（主 /ws）；媒体帧只走 /ws/voice。
const (
	TypeSessionStarted  = "voice.session.started"
	TypeSessionEnded    = "voice.session.ended"
	TypeUtterance       = "voice.utterance"
	TypeHandoffStarted  = "voice.handoff.started"
	TypeHandoffEnded    = "voice.handoff.ended"
	TypeHandoffProgress = "voice.handoff.progress"
)

// 交接来源。
const (
	HandoffSourceUI       = "ui"
	HandoffSourceOmniTool = "omni_tool"
	HandoffSourceBot      = "bot"
)

// AskBotToolName 上游 Realtime 唯一工具名：Omni → Host → Bot。
const AskBotToolName = "ask_bot"
