package store

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"autoai/agent/internal/testdb"
)

func TestMarkFormReplyAnswered(t *testing.T) {
	s := NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	sid := "form-mark-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	t.Cleanup(func() {
		_ = s.Exec(ctx, `DELETE FROM bot_im_messages WHERE session_id = $1`, sid)
		_ = s.Exec(ctx, `DELETE FROM session_events WHERE session_id = $1`, sid)
	})

	insertForm := func(callID, eventID string) {
		t.Helper()
		payload, err := json.Marshal(map[string]any{
			"type":      "channel.reply",
			"sessionId": sid,
			"data": map[string]any{
				"kind":      "form",
				"title":     "部署",
				"callId":    callID,
				"questions": []any{map[string]any{"question": "环境？"}},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Exec(ctx, `INSERT INTO session_events (id, session_id, event_type, payload_json, created_at)
			VALUES ($1, $2, 'channel.reply', $3, $4)`,
			eventID, sid, payload, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			t.Fatal(err)
		}
		if err := s.UpsertBotImMessage(ctx, sid, "", BotImMessage{
			ID:   "reply-form:" + sid + ":" + callID,
			Role: "assistant",
			Type: "form",
			Text: "部署",
			Meta: map[string]any{
				"title":     "部署",
				"callId":    callID,
				"questions": []any{map[string]any{"question": "环境？"}},
			},
			At: time.Now().UTC().Format(time.RFC3339Nano),
		}); err != nil {
			t.Fatal(err)
		}
	}
	insertForm("c-done", sid+"-done")
	insertForm("c-open", sid+"-open")

	if err := s.MarkFormReplyAnswered(ctx, sid, "c-done"); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkFormReplyAnswered(ctx, sid, "missing"); err == nil {
		t.Fatal("missing form must fail")
	}

	page, err := s.ListBotImPage(ctx, sid, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	var done, open BotImMessage
	for _, msg := range page.Messages {
		switch msg.Meta["callId"] {
		case "c-done":
			done = msg
		case "c-open":
			open = msg
		}
	}
	if done.Meta["answered"] != true {
		t.Fatalf("replay answered=%v", done.Meta["answered"])
	}
	if _, ok := open.Meta["answered"]; ok {
		t.Fatalf("other form must stay open: %+v", open.Meta)
	}

	rows, err := s.ListSessionEvents(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	answered := map[string]bool{}
	for _, row := range rows {
		var payload map[string]any
		if err := json.Unmarshal([]byte(row.PayloadJSON), &payload); err != nil {
			t.Fatal(err)
		}
		data, _ := payload["data"].(map[string]any)
		callID, _ := data["callId"].(string)
		_, marked := data["answered"]
		answered[callID] = marked && data["answered"] == true
	}
	if !answered["c-done"] {
		t.Fatalf("event answered=%v", answered)
	}
	if answered["c-open"] {
		t.Fatal("other event was marked")
	}
}
