package channel

import "testing"

func TestWakeReplyData(t *testing.T) {
	got, err := wakeReplyData(map[string]any{"text": "好的", "peer": "dev", "chatType": "single"})
	if err != nil {
		t.Fatal(err)
	}
	if got["text"] != "好的" || got["peer"] != "dev" || got["chatType"] != "single" {
		t.Fatalf("data=%v", got)
	}
	got, err = wakeReplyData(map[string]any{"text": "群里说", "group": "g1", "chat_type": "group"})
	if err != nil {
		t.Fatal(err)
	}
	if got["peer"] != "g1" || got["chatType"] != "group" {
		t.Fatalf("data=%v", got)
	}
	if _, err := wakeReplyData(map[string]any{"text": "hi"}); err == nil {
		t.Fatal("peer required")
	}
	got, err = wakeReplyData(map[string]any{
		"peer": "g1", "chatType": "group", "path": "state/api.md", "absPath": "/ws/state/api.md", "name": "api.md",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got["text"] != nil || got["absPath"] != "/ws/state/api.md" || got["kind"] != "file" || got["peer"] != "g1" || got["chatType"] != "group" {
		t.Fatalf("file data=%v", got)
	}
	if _, err := wakeReplyData(map[string]any{"peer": "g1"}); err == nil {
		t.Fatal("text or file required")
	}
}
