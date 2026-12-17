package channel

import (
	"testing"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/wsx"
)

func TestBroadcastEnvChangedReachesOwnerConnections(t *testing.T) {
	var owner, other []wsx.Envelope
	m := &Manager{channelConns: map[string]*channelConnection{
		"idle":  {id: "idle", userID: "u1", channel: app.ChannelWeb, push: func(e wsx.Envelope) error { owner = append(owner, e); return nil }},
		"other": {id: "other", userID: "u2", channel: app.ChannelWeb, push: func(e wsx.Envelope) error { other = append(other, e); return nil }},
	}}
	m.BroadcastEnvChanged("s-new", "u1", map[string]string{"LLM_PROVIDER_ID": "deepseek"})
	if len(owner) != 1 || owner[0].Type != "session.env.changed" || owner[0].SessionID != "s-new" {
		t.Fatalf("owner connection must receive env change of unattached session: %+v", owner)
	}
	env := owner[0].Data.(map[string]any)["env"].(map[string]string)
	if env["LLM_PROVIDER_ID"] != "deepseek" {
		t.Fatalf("env patch = %v", env)
	}
	if len(other) != 0 {
		t.Fatalf("other user must not receive: %+v", other)
	}
}

func TestFocusChannelSessionRoutesByAttachedSession(t *testing.T) {
	desk := &channelConnection{id: "desk", userID: "u1"}
	web := &channelConnection{id: "web", userID: "u1"}
	m := &Manager{
		channelConns: map[string]*channelConnection{"desk": desk, "web": web},
	}
	m.FocusChannelSession("s1", "desk")
	m.FocusChannelSession("s2", "web")
	if !connReceivesSession(desk, "s1", "u1") {
		t.Fatal("desk must receive s1")
	}
	if connReceivesSession(web, "s1", "u1") {
		t.Fatal("web must not receive s1")
	}
}

func TestFocusChannelSessionOverwritesPrevious(t *testing.T) {
	desk := &channelConnection{id: "desk", userID: "u1", sessionID: "s1"}
	m := &Manager{channelConns: map[string]*channelConnection{"desk": desk}}
	m.FocusChannelSession("s2", "desk")
	if connReceivesSession(desk, "s1", "u1") {
		t.Fatal("after leaving s1, desk must not receive s1")
	}
}

func TestUnfocusedConnDoesNotReceive(t *testing.T) {
	idle := &channelConnection{id: "idle", userID: "u1"}
	if connReceivesSession(idle, "s1", "u1") {
		t.Fatal("connection with no session must not receive")
	}
}

func TestListenKeepsOtherSessions(t *testing.T) {
	desk := &channelConnection{id: "desk", userID: "u1"}
	m := &Manager{channelConns: map[string]*channelConnection{"desk": desk}}
	m.ListenChannelSession("s1", "desk")
	m.ListenChannelSession("s2", "desk")
	if !connReceivesSession(desk, "s1", "u1") || !connReceivesSession(desk, "s2", "u1") {
		t.Fatal("listen s2 must not drop s1")
	}
}

func TestListenAllReceivesAnySession(t *testing.T) {
	plugin := &channelConnection{id: "p", userID: "u1"}
	m := &Manager{channelConns: map[string]*channelConnection{"p": plugin}}
	m.ListenChannelSession(app.ChannelListenAll, "p")
	if !connReceivesSession(plugin, "s1", "u1") || !connReceivesSession(plugin, "s2", "u1") {
		t.Fatal("listen=* must receive every session")
	}
}

func TestTwoConnectionsBothReceiveSameSession(t *testing.T) {
	a := &channelConnection{id: "a", userID: "u1"}
	b := &channelConnection{id: "b", userID: "u1"}
	m := &Manager{channelConns: map[string]*channelConnection{"a": a, "b": b}}
	m.ListenChannelSession("s1", "a")
	m.ListenChannelSession("s1", "b")
	if !connReceivesSession(a, "s1", "u1") || !connReceivesSession(b, "s1", "u1") {
		t.Fatal("both subscribers must receive")
	}
}

func TestUnlistenRemovesSession(t *testing.T) {
	desk := &channelConnection{id: "desk", userID: "u1"}
	m := &Manager{channelConns: map[string]*channelConnection{"desk": desk}}
	m.ListenChannelSession("s1", "desk")
	m.ListenChannelSession("s2", "desk")
	m.UnlistenChannelSession("s1", "desk")
	if connReceivesSession(desk, "s1", "u1") {
		t.Fatal("unlistened session must not receive")
	}
	if !connReceivesSession(desk, "s2", "u1") {
		t.Fatal("other listened session must still receive")
	}
}

func TestWsPayloadIsUserPrompt(t *testing.T) {
	if !wsPayloadIsUserPrompt([]byte(`{"type":"prompt","sessionId":"s","text":"hi"}`)) {
		t.Fatal("prompt must enqueue")
	}
	if wsPayloadIsUserPrompt([]byte(`{"type":"listen","sessionId":"s"}`)) {
		t.Fatal("listen must never enqueue")
	}
	if wsPayloadIsUserPrompt([]byte(`{"type":"noop","sessionId":"s"}`)) {
		t.Fatal("unknown control must never enqueue")
	}
	if !wsPayloadIsWake([]byte(`{"type":"wake","sessionId":"s","text":"hi"}`)) {
		t.Fatal("wake must enqueue")
	}
	if !wsPayloadIsAppend([]byte(`{"type":"append","sessionId":"s","text":"hi"}`)) {
		t.Fatal("append must be recognized")
	}
	if wsIngressBeat([]byte(`{"type":"wake","text":"hi"}`)) != "wake" {
		t.Fatal("wake beat")
	}
	if wsIngressBeat([]byte(`{"type":"prompt","text":"hi"}`)) != "" {
		t.Fatal("prompt beat must be empty")
	}
}

func TestPromptImagesFromPayload(t *testing.T) {
	imgs := promptImagesFromPayload([]byte(`{"type":"prompt","text":"hi","images":[{"mime":"image/png","base64":"abc"},{"mime":"image/jpeg","data":"xyz"},{"base64":""}]}`))
	if len(imgs) != 2 {
		t.Fatalf("got %d images", len(imgs))
	}
	if imgs[0].MIME != "image/png" || imgs[0].Base64 != "abc" {
		t.Fatalf("first=%+v", imgs[0])
	}
	if imgs[1].MIME != "image/jpeg" || imgs[1].Base64 != "xyz" {
		t.Fatalf("second=%+v", imgs[1])
	}
}
