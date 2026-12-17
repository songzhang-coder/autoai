package channel

// SessionPlan 入站计划：标明会话与通道；每轮结束后若 SESSION_KEEPALIVE 未开则关闭后端。
type SessionPlan struct {
	UserSessionID string
	ChannelType   string
}
