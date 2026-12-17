package channel

import (
	"context"
	"log/slog"
	"strings"

	"autoai/agent/internal/agentloop/tools"
)

// EventQuestion 历史提问事件名；正路径与 Reply type=form 相同（登记待决策 + channel.reply）。
const EventQuestion = "question"

// answerQuestionViaPlugin 把 Cursor ask_question 并进异步表单正路径：
// decide.add + channel.reply，随即回 Cursor cancelled 结束本轮；用户作答后经 form_answer/wake 续跑。
func (m *Manager) answerQuestionViaPlugin(sessionID string, data map[string]any) {
	reply := map[string]any{"requestId": strings.TrimSpace(stringValue(data["requestId"], "")), "behavior": "deny"}
	if acpID, ok := data["acpRequestId"]; ok {
		reply["acpRequestId"] = acpID
	}
	input, _ := data["input"].(map[string]any)
	if input == nil {
		input = map[string]any{}
	}
	sess, ok := m.sessionInfo(sessionID)
	if !ok {
		slog.Warn("cursor ask_question: session not attached", "sessionId", sessionID)
		return
	}
	tc, err := m.hostToolContext(context.Background(), sessionID, sess)
	if err != nil {
		slog.Warn("cursor ask_question: host context failed", "sessionId", sessionID, "err", err)
		return
	}
	tc.ToolUseID = strings.TrimSpace(stringValue(data["toolCallId"], ""))
	questions, _ := input["questions"].([]any)
	if len(questions) == 0 {
		slog.Warn("cursor ask_question: empty questions", "sessionId", sessionID)
		m.respondCursorAsk(sessionID, reply)
		return
	}
	title := strings.TrimSpace(stringValue(input["title"], ""))
	if _, err := tools.RegisterForm(context.Background(), tc, title, questions); err != nil {
		slog.Warn("cursor ask_question: register form", "sessionId", sessionID, "err", err)
	}
	// 正路径：不阻塞等答；回 cancelled 收口本轮，答案经 IM/通道作答后 wake。
	m.respondCursorAsk(sessionID, reply)
	m.endTurnAwaitingUser(sessionID, "ask_question")
}

func (m *Manager) respondCursorAsk(sessionID string, reply map[string]any) {
	be := m.backendForSession(sessionID)
	if be == nil || !be.Alive() || be.Protocol() != backendProtocolCursor {
		return
	}
	if err := be.RespondPermission(reply); err != nil {
		slog.Warn("cursor ask_question reply failed", "sessionId", sessionID, "err", err)
	}
}
