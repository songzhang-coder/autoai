package channel

import (
	"autoai/agent/internal/runner"
)

// IngressMessage 统一入站信封：经 DispatchIngress 进入 ExecutePrompt。
type IngressMessage struct {
	Plan       SessionPlan
	QueueID    string
	UserID     string
	Text       string
	Meta       map[string]any
	RawPayload []byte
	OnEvent    func(runner.Event) error
	Beat       string
}
