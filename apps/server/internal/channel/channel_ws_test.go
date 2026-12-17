package channel

import (
	"context"
	"sync"
	"testing"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/common/wsx"
	"autoai/agent/internal/testdb"
)

func TestPushEnvelopeSendsAllTypesToListenedChannels(t *testing.T) {
	m := NewManager(store.NewFromDB(testdb.OpenDB(t)), config.Config{})
	user, sid := "u-channel", "sess-channel"
	m.mu.Lock()
	m.sessions[sid] = app.SessionAttachResult{SessionID: sid, UserID: user}
	m.mu.Unlock()

	var webGot, pluginGot []string
	var mu sync.Mutex
	webID, err := m.RegisterChannelConnection(context.Background(), app.ChannelConnectionRequest{
		UserID:  user,
		Channel: app.ChannelWeb,
		Push: func(env wsx.Envelope) error {
			mu.Lock()
			webGot = append(webGot, env.Type)
			mu.Unlock()
			return nil
		},
	})
	if err != nil || webID == "" {
		t.Fatalf("web register: %v %q", err, webID)
	}
	pluginID, err := m.RegisterChannelConnection(context.Background(), app.ChannelConnectionRequest{
		UserID:    user,
		Channel:   "demo",
		ListenAll: true,
		Push: func(env wsx.Envelope) error {
			mu.Lock()
			pluginGot = append(pluginGot, env.Type)
			mu.Unlock()
			return nil
		},
	})
	if err != nil || pluginID == "" {
		t.Fatalf("plugin register: %v %q", err, pluginID)
	}
	m.ListenChannelSession(sid, webID)

	for _, typ := range []string{"conversation.delta", "turn.progress", "turn.terminal", "session.env.changed"} {
		if err := m.pushEnvelope(sid, wsx.NewRunnerEvent(sid, user, typ, map[string]any{"ok": true})); err != nil {
			t.Fatal(err)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	want := []string{"conversation.delta", "turn.progress", "turn.terminal", "session.env.changed"}
	if !equalStrings(webGot, want) || !equalStrings(pluginGot, want) {
		t.Fatalf("web=%v plugin=%v want=%v", webGot, pluginGot, want)
	}
}

func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
