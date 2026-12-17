package channel

import (
	"context"
	"fmt"
	"strings"
	"time"

	"autoai/agent/internal/common/store"
	"autoai/agent/internal/common/wsx"

	"github.com/google/uuid"
)

// RecallUserMessage 撤回用户输入：停下本会话的 turn，再把 main 从 index 起的消息
// 从尾部逐条 message_removed（落库并推给浏览器）。index < 0 表示消息尚未进入时间线，只停 turn。
// 下一轮模型上下文按截断后的历史冷启动；Cursor 自带上下文，下一轮提示词开头说明撤回。
// 工具的副作用撤不回，这一轮已调用工具时拒绝撤回。
func (m *Manager) RecallUserMessage(ctx context.Context, userID, sessionID string, index int) error {
	if index >= 0 {
		main, err := m.mainSlots(ctx, sessionID)
		if err != nil {
			return err
		}
		if index >= len(main) || stringValue(main[index]["type"], "") != "user" {
			return fmt.Errorf("index %d is not a user message", index)
		}
		if hasToolCall(main[index:]) {
			return fmt.Errorf("已调用工具的消息不能撤回")
		}
	}
	m.stopSessionTurn(sessionID, userID, "recall", "recalled by user")
	m.waitPromptJobSettled(ctx, sessionID)
	if index < 0 {
		return nil
	}
	main, err := m.mainSlots(ctx, sessionID)
	if err != nil {
		return err
	}
	if hasToolCall(main[index:]) {
		return fmt.Errorf("已调用工具的消息不能撤回")
	}
	for i := len(main) - 1; i >= index; i-- {
		if err := m.pushEnvelope(sessionID, wsx.Envelope{
			ProtocolVersion: wsx.ProtocolVersion,
			EventID:         uuid.NewString(),
			SessionID:       sessionID,
			RunID:           "main",
			Seq:             m.nextSeq(sessionID),
			Timestamp:       time.Now().UTC(),
			OwnerUserID:     userID,
			Kind:            "delta",
			Type:            TypeItemRemoved,
			Data:            map[string]any{"index": i},
		}); err != nil {
			return err
		}
	}
	if err := m.store.DeleteContextCheckpointsAfter(ctx, sessionID, index); err != nil {
		return err
	}
	m.resetPromptTurnStream(sessionID)
	m.mu.Lock()
	m.acpNextIndex[sessionID] = index
	m.recallNotes[sessionID] = append(m.recallNotes[sessionID], userMessageText(main[index]))
	m.mu.Unlock()
	return nil
}

func (m *Manager) mainSlots(ctx context.Context, sessionID string) ([]map[string]any, error) {
	records, err := m.store.ListSessionEvents(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return store.RebuildMainSlots(records)
}

// hasToolCall 判断消息里是否有 tool_use / tool_result 块。
func hasToolCall(messages []map[string]any) bool {
	for _, message := range messages {
		body, _ := message["message"].(map[string]any)
		content, _ := body["content"].([]any)
		for _, item := range content {
			block, _ := item.(map[string]any)
			if t := stringValue(block["type"], ""); t == "tool_use" || t == "tool_result" {
				return true
			}
		}
	}
	return false
}


// takeRecallNote 取出并清空本会话待告知模型的撤回说明。
func (m *Manager) takeRecallNote(sessionID string) string {
	m.mu.Lock()
	texts := m.recallNotes[sessionID]
	delete(m.recallNotes, sessionID)
	m.mu.Unlock()
	if len(texts) == 0 {
		return ""
	}
	return "<recalled_messages>\n用户撤回了下列消息及你之后的回复与操作，后续以本条消息为准：\n- " +
		strings.Join(texts, "\n- ") + "\n</recalled_messages>"
}

// userMessageText 取用户消息的文本块。
func userMessageText(message map[string]any) string {
	body, _ := message["message"].(map[string]any)
	switch content := body["content"].(type) {
	case string:
		return strings.TrimSpace(content)
	case []any:
		parts := []string{}
		for _, item := range content {
			block, _ := item.(map[string]any)
			if stringValue(block["type"], "") == "text" {
				parts = append(parts, strings.TrimSpace(stringValue(block["text"], "")))
			}
		}
		return strings.TrimSpace(strings.Join(parts, " "))
	}
	return ""
}
