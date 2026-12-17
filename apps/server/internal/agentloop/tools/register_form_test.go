package tools

import (
	"context"
	"testing"
)

func TestRegisterFormPushesChannelReply(t *testing.T) {
	t.Parallel()
	var replies []map[string]any
	var gotEvent string
	tc := &Context{
		EmitChannelReply: func(data map[string]any) { replies = append(replies, data) },
		EmitEvent: func(_ context.Context, event string, payload map[string]any, _ string) (EventOutcome, error) {
			gotEvent = event
			return EventOutcome{
				Delivered: 1,
				Result: map[string]any{
					"form": map[string]any{
						"items": []any{map[string]any{"id": "1", "title": "环境"}},
					},
				},
			}, nil
		},
	}
	out, err := RegisterForm(context.Background(), tc, "确认", []any{
		map[string]any{"question": "环境", "options": []any{map[string]any{"label": "测"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotEvent != "decide.add" {
		t.Fatalf("event=%s", gotEvent)
	}
	if out["form"] == nil {
		t.Fatalf("out=%v", out)
	}
	if len(replies) != 1 || replies[0]["kind"] != ReplyKindForm {
		t.Fatalf("replies=%v", replies)
	}
	if replies[0]["callId"] == "" {
		t.Fatal("missing callId")
	}
}
