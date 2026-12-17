package channel

import (
	"context"
	"encoding/json"
	"strings"
)

// DispatchIngress 统一入站调度：执行 prompt；每轮结束后由 ExecutePrompt 按 SESSION_KEEPALIVE 决定是否关闭后端。
func (m *Manager) DispatchIngress(ctx context.Context, msg IngressMessage) error {
	plan := msg.Plan
	sessionID := NormalizeSessionID(plan.UserSessionID)
	if sessionID == "" {
		return nil
	}
	text := msg.Text
	payload := msg.RawPayload
	beat := strings.TrimSpace(msg.Beat)
	if beat == "" {
		beat = metaString(msg.Meta, "beat")
	}
	source := strings.TrimSpace(plan.ChannelType)
	if payload == nil {
		body := map[string]any{
			"type":   "prompt",
			"text":   text,
			"source": source,
			"meta":   msg.Meta,
		}
		if beat != "" {
			body["scheduledTrigger"] = true
			body["beat"] = beat
		}
		payload, _ = json.Marshal(body)
	}
	return m.ExecutePrompt(ctx, PromptJob{
		Source:    source,
		UserID:    msg.UserID,
		SessionID: sessionID,
		QueueID:   msg.QueueID,
		Text:      text,
		Metadata:  msg.Meta,
		Plan:      plan,
		OnEvent:   msg.OnEvent,
		Beat:      beat,
	}, payload)
}
