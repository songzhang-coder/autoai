package tools

import (
	"context"
	"fmt"
	"strings"

	"autoai/agent/internal/kernel"

	"github.com/google/uuid"
)

// RegisterForm 与 Reply type=form 同形：decide.add 登记待决策，推 channel.reply，立刻返回。
// 用户作答经 IM / 通道卡片 → form_answer / channel_answer → wake，不阻塞本轮。
func RegisterForm(ctx context.Context, tc *Context, title string, questions []any) (map[string]any, error) {
	if tc == nil {
		return nil, fmt.Errorf("tool context is required")
	}
	if tc.EmitChannelReply == nil {
		return nil, fmt.Errorf("channel reply is not configured for this session")
	}
	if tc.EmitEvent == nil {
		return nil, fmt.Errorf("event bus is not configured for this session")
	}
	if len(questions) == 0 {
		return nil, fmt.Errorf("questions is required")
	}
	items := questionsToDecideItems(questions)
	if len(items) == 0 {
		return nil, fmt.Errorf("questions need at least one question text")
	}
	out, err := tc.EmitEvent(ctx, "decide.add", map[string]any{"items": items}, kernel.EventRequest)
	if err != nil {
		return nil, err
	}
	if out.NoSubscriber {
		return nil, fmt.Errorf("no plugin in this session subscribes to decide.add (install decide)")
	}
	result := out.Result
	if result == nil {
		result = map[string]any{}
	}
	formItems := replyFormItems(result)
	callID := uuid.NewString()
	data := map[string]any{
		"kind":   ReplyKindForm,
		"callId": callID,
		"items":  formItems,
	}
	if title = strings.TrimSpace(title); title != "" {
		data["title"] = title
	}
	if qs := replyQuestionsFromItems(formItems, questions); len(qs) > 0 {
		data["questions"] = qs
	}
	tc.EmitChannelReply(data)
	return result, nil
}
