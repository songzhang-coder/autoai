package channel

import (
	"context"
	"fmt"
	"strings"

	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/common/app"
)

// emitQuestionHostForm 把 Emit question 并进 Reply type=form 正路径：登记待决策 + channel.reply，立刻返回。
func (m *Manager) emitQuestionHostForm(ctx context.Context, sessionID string, req app.EventRequest) (app.EventResult, error) {
	sess, ok := m.sessionInfo(sessionID)
	if !ok {
		return app.EventResult{}, fmt.Errorf("session is not attached")
	}
	tc, err := m.hostToolContext(ctx, sessionID, sess)
	if err != nil {
		return app.EventResult{}, err
	}
	tc.ToolUseID = strings.TrimSpace(req.ToolUseID)
	payload := req.Payload
	if payload == nil {
		payload = map[string]any{}
	}
	questions, _ := payload["questions"].([]any)
	if len(questions) == 0 {
		return app.EventResult{}, fmt.Errorf("questions is required")
	}
	title := strings.TrimSpace(stringValue(payload["title"], ""))
	result, err := tools.RegisterForm(ctx, tc, title, questions)
	if err != nil {
		return app.EventResult{}, err
	}
	return app.EventResult{Result: result, Delivered: 1}, nil
}
