package channel

import (
	"context"
	"errors"
	"testing"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/wsx"
	"autoai/agent/internal/kernel"
)

// TestDeliverNotifyPushesEventFailed 通知订阅者失败时，会话页面收到一条只走实时的 event.failed。
func TestDeliverNotifyPushesEventFailed(t *testing.T) {
	var got []wsx.Envelope
	m := &Manager{
		sessions: map[string]app.SessionAttachResult{"s1": {UserID: "u1"}},
		channelConns: map[string]*channelConnection{
			"c": {id: "c", userID: "u1", sessionID: "s1", listens: map[string]struct{}{"s1": {}}, push: func(e wsx.Envelope) error { got = append(got, e); return nil }},
		},
	}
	pkg := turnPlugin(t, "files", `{"event":"file.open","action":"sync"}`).Package
	fail := errors.New("文件不存在")
	tc := &tools.Context{
		UserID:         "u1",
		SessionID:      "s1",
		EnabledPlugins: []plugins.Package{pkg},
		PluginAction: func(context.Context, string, string, tools.PluginActionCall) (map[string]any, error) {
			return nil, fail
		},
	}
	req := app.EventRequest{Event: "file.open", Mode: kernel.EventNotify, Payload: map[string]any{"file": "missing.go"}}
	m.deliverNotify(tc, "s1", req, kernel.Subscriber{Plugin: "files", Action: "sync"})

	if len(got) != 1 || got[0].Type != EventFailed || got[0].SessionID != "s1" {
		t.Fatalf("pushed=%+v", got)
	}
	data := got[0].Data.(map[string]any)
	if data["event"] != "file.open" || data["plugin"] != "files" || data["action"] != "sync" || data["error"] != fail.Error() {
		t.Fatalf("data=%v", data)
	}
	if !liveOnlyEnvelope(EventFailed) {
		t.Fatal("event.failed must stay out of session history")
	}

	got = nil
	tc.PluginAction = func(context.Context, string, string, tools.PluginActionCall) (map[string]any, error) {
		return map[string]any{}, nil
	}
	m.deliverNotify(tc, "s1", req, kernel.Subscriber{Plugin: "files", Action: "sync"})
	if len(got) != 0 {
		t.Fatalf("successful notify must push nothing: %+v", got)
	}
}
