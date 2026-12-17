package channel

import (
	"testing"

	"autoai/agent/internal/common/store"
)

func TestFirstBindingSession(t *testing.T) {
	if got := firstBindingSession(nil); got != "" {
		t.Fatalf("empty=%q", got)
	}
	got := firstBindingSession([]ChannelBinding{
		{SlotID: "a", BotID: "b1", SessionID: ""},
		{SlotID: "b", BotID: "b2", SessionID: "s2"},
		{SlotID: "c", BotID: "b3", SessionID: "s3"},
	})
	if got != "s2" {
		t.Fatalf("got=%q want s2", got)
	}
}

func TestListenUnboundBots(t *testing.T) {
	bots := []store.Bot{{ID: "newest"}, {ID: "older"}}
	if got := listenUnboundBots("im-proxy", bots); got != nil {
		t.Fatalf("proxy unbound must not start: %+v", got)
	}
	got := listenUnboundBots("bot", bots)
	if len(got) != 2 {
		t.Fatalf("bot=%+v want all", got)
	}
	if dream := listenUnboundBots("dream", bots); len(dream) != 2 {
		t.Fatalf("dream=%+v want all", dream)
	}
	if listenUnboundBots("im-proxy", nil) != nil {
		t.Fatal("empty bots")
	}
}
