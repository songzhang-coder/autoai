package channel

import (
	"testing"

	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
)

func TestFormSessionRouting(t *testing.T) {
	if got := formDeliverySession("long-1", "assistant-1", true); got != "assistant-1" {
		t.Fatalf("expected assistant session, got %q", got)
	}
	if got := formDeliverySession("long-1", "assistant-1", false); got != "long-1" {
		t.Fatalf("short session must not redirect, got %q", got)
	}
	if got := formDeliverySession("long-1", " long-1 ", true); got != "long-1" {
		t.Fatalf("self redirect must be skipped, got %q", got)
	}
	if got := formReplySession("long-1", "assistant-1", true, map[string]any{"kind": "form"}); got != "assistant-1" {
		t.Fatalf("form reply should route to assistant, got %q", got)
	}
	if got := formReplySession("long-1", "assistant-1", true, map[string]any{"kind": "text"}); got != "long-1" {
		t.Fatalf("text reply should stay on session, got %q", got)
	}
	if got := formEventSession("long-1", "assistant-1", "decide.add", true); got != "assistant-1" {
		t.Fatalf("decide.add should route to assistant, got %q", got)
	}
	if got := formEventSession("long-1", "assistant-1", "other", true); got != "long-1" {
		t.Fatalf("other event should stay, got %q", got)
	}
}

func TestScheduledRunID(t *testing.T) {
	if got := scheduledRunID(nil); got != "" {
		t.Fatalf("nil output should be empty, got %q", got)
	}
	if got := scheduledRunID(map[string]any{"runId": "  run-42 "}); got != "run-42" {
		t.Fatalf("unexpected runId %q", got)
	}
	if got := scheduledRunID(map[string]any{"runId": 7}); got != "" {
		t.Fatalf("non-string runId should be empty, got %q", got)
	}
}

func TestPageSessionRows(t *testing.T) {
	rows := []store.SessionSummaryRecord{{SessionID: "s1"}, {SessionID: "s2"}, {SessionID: "s3"}}
	if got := pageSessionRows(rows, 2, 1); len(got) != 2 || got[0].SessionID != "s2" || got[1].SessionID != "s3" {
		t.Fatalf("unexpected page: %#v", got)
	}
	if got := pageSessionRows(rows, 0, 2); len(got) != 1 || got[0].SessionID != "s3" {
		t.Fatalf("limit 0 should keep tail, got %#v", got)
	}
	if got := pageSessionRows(rows, 10, 5); len(got) != 0 || got == nil {
		t.Fatalf("offset past end should be empty slice, got %#v", got)
	}
}

func TestSessionSummaryItem(t *testing.T) {
	summary := store.SessionSummaryRecord{
		SessionID:   "s-1",
		OwnerUserID: "local",
		BotID:       " bot-1 ",
		Title:       "我的标题",
		TitleSource: store.TitleSourceUser,
		FirstPrompt: "hello",
		CreatedAt:   "2026-01-02T03:04:05Z",
		UpdatedAt:   "2026-01-02T03:04:06.123Z",
		EventCount:  7,
		Status:      "idle",
		LastError:   "",
	}
	item := sessionSummaryItem(summary, true, map[string]string{kernel.KeySessionKeepalive: "1"})
	if item["id"] != "s-1" || item["userId"] != "local" || item["botId"] != "bot-1" {
		t.Fatalf("unexpected identity fields: %#v", item)
	}
	if item["customTitle"] != "我的标题" || item["aiTitle"] != "" {
		t.Fatalf("unexpected title fields: %#v", item)
	}
	if item["createdAt"] != int64(1767323045000) || item["lastModified"] != int64(1767323046123) {
		t.Fatalf("unexpected timestamps: %#v / %#v", item["createdAt"], item["lastModified"])
	}
	if item["running"] != true || item["keepalive"] != true {
		t.Fatalf("unexpected running/tag fields: %#v", item)
	}

	ai := sessionSummaryItem(store.SessionSummaryRecord{SessionID: "s-2", Title: "AI 标题", TitleSource: "ai"}, false, nil)
	if ai["customTitle"] != "" || ai["aiTitle"] != "AI 标题" || ai["createdAt"] != nil {
		t.Fatalf("unexpected ai summary: %#v", ai)
	}
}

func TestSessionTimeMillis(t *testing.T) {
	if got := sessionTimeMillis(""); got != nil {
		t.Fatalf("empty should be nil, got %#v", got)
	}
	if got := sessionTimeMillis("not-a-time"); got != nil {
		t.Fatalf("invalid should be nil, got %#v", got)
	}
	if got := sessionTimeMillis("2026-01-02T03:04:05Z"); got != int64(1767323045000) {
		t.Fatalf("unexpected millis %#v", got)
	}
}

func TestChannelReplyDeliversFormatHelpers(t *testing.T) {
	cases := []struct {
		name string
		data map[string]any
		want bool
	}{
		{"text", map[string]any{"kind": tools.ReplyKindText, "text": "hi"}, true},
		{"empty text", map[string]any{"kind": tools.ReplyKindText, "text": "  "}, false},
		{"image path", map[string]any{"kind": tools.ReplyKindImage, "path": "/tmp/a.png"}, true},
		{"file absPath", map[string]any{"kind": tools.ReplyKindFile, "absPath": "/tmp/a.bin"}, true},
		{"image empty", map[string]any{"kind": tools.ReplyKindImage}, false},
		{"form", map[string]any{"kind": tools.ReplyKindForm}, true},
		{"unknown", map[string]any{"kind": "other"}, false},
	}
	for _, tc := range cases {
		if got := channelReplyDelivers(tc.data); got != tc.want {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}
