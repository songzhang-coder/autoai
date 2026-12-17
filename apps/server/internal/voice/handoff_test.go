package voice

import (
	"context"
	"sync"
	"testing"
)

type fakeHooks struct {
	mu     sync.Mutex
	ingest []string
	events []string
	runID  string
	err    error
}

func (f *fakeHooks) SessionOwner(string) (string, bool) { return "u1", true }
func (f *fakeHooks) VoiceEnv(context.Context, string, string) (map[string]string, error) {
	return map[string]string{}, nil
}
func (f *fakeHooks) VoiceInstructions(context.Context, string, string) string { return "base" }
func (f *fakeHooks) PushVoiceEvent(_ string, _ string, typ string, _ map[string]any) {
	f.mu.Lock()
	f.events = append(f.events, typ)
	f.mu.Unlock()
}
func (f *fakeHooks) IngestHandoff(_ context.Context, _ string, text string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ingest = append(f.ingest, text)
	if f.err != nil {
		return "", f.err
	}
	if f.runID == "" {
		f.runID = "run-1"
	}
	return f.runID, nil
}

type fakeUp struct {
	mu       sync.Mutex
	spoken   []string
	toolOut  []string
	askDone  []string
	barge    int
	instruct []string
}

func (u *fakeUp) WriteAudio([]byte)                      {}
func (u *fakeUp) Commit()                                {}
func (u *fakeUp) BargeIn()                               { u.mu.Lock(); u.barge++; u.mu.Unlock() }
func (u *fakeUp) SpeakText(text string)                  { u.mu.Lock(); u.spoken = append(u.spoken, text); u.mu.Unlock() }
func (u *fakeUp) UpdateInstructions(s string)            { u.mu.Lock(); u.instruct = append(u.instruct, s); u.mu.Unlock() }
func (u *fakeUp) SubmitToolOutput(callID, output string) { u.mu.Lock(); u.toolOut = append(u.toolOut, callID+":"+output); u.mu.Unlock() }
func (u *fakeUp) CompleteAskBot(callID, request, output string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.askDone = append(u.askDone, callID+"|"+request+"|"+output)
	id := callID
	if id == "" {
		id = "ask_ui"
	}
	u.toolOut = append(u.toolOut, id+":"+output)
}
func (u *fakeUp) Close() {}

func TestRequestHandoffBindsRunAndDeliversToolResult(t *testing.T) {
	hooks := &fakeHooks{runID: "run-abc"}
	h := NewHub(hooks)
	br := newBridge(h, "s1", "u1", Config{BaseURL: "wss://x", Protocol: "realtime-sts"}, hooks)
	up := &fakeUp{}
	br.up = up
	h.byID["s1"] = br

	if err := h.RequestHandoff(context.Background(), "s1", "查一下日历", HandoffSourceUI); err != nil {
		t.Fatal(err)
	}
	br.mu.Lock()
	if br.activeHandoff == nil || br.activeHandoff.RunID != "run-abc" {
		br.mu.Unlock()
		t.Fatalf("handoff=%v", br.activeHandoff)
	}
	br.mu.Unlock()

	h.SpeakHandoffReply("s1", "其他回合", "run-other")
	up.mu.Lock()
	if len(up.askDone) != 0 || len(up.spoken) != 0 {
		up.mu.Unlock()
		t.Fatalf("should ignore other run: ask=%v spoken=%v", up.askDone, up.spoken)
	}
	up.mu.Unlock()

	h.SpeakHandoffReply("s1", "会议在三点", "run-abc")
	up.mu.Lock()
	if len(up.spoken) != 0 {
		up.mu.Unlock()
		t.Fatalf("handoff must not SpeakText: %v", up.spoken)
	}
	if len(up.askDone) != 1 || up.askDone[0] != "|查一下日历|会议在三点" {
		up.mu.Unlock()
		t.Fatalf("askDone=%v", up.askDone)
	}
	if up.barge != 0 {
		up.mu.Unlock()
		t.Fatalf("tool deliver should not BargeIn, barge=%d", up.barge)
	}
	up.mu.Unlock()

	h.EndHandoff("s1", "run-other")
	br.mu.Lock()
	if br.activeHandoff == nil {
		br.mu.Unlock()
		t.Fatal("wrong run should not end handoff")
	}
	br.mu.Unlock()

	h.EndHandoff("s1", "run-abc")
	br.mu.Lock()
	if br.activeHandoff != nil {
		br.mu.Unlock()
		t.Fatal("expected handoff cleared")
	}
	br.mu.Unlock()
}

func TestRequestHandoffMergesWhileActive(t *testing.T) {
	hooks := &fakeHooks{runID: "run-1"}
	h := NewHub(hooks)
	br := newBridge(h, "s1", "u1", Config{BaseURL: "wss://x"}, hooks)
	br.up = &fakeUp{}
	h.byID["s1"] = br

	if err := h.RequestHandoff(context.Background(), "s1", "第一句", HandoffSourceUI); err != nil {
		t.Fatal(err)
	}
	if err := h.RequestHandoff(context.Background(), "s1", "第二句", HandoffSourceUI); err != nil {
		t.Fatal(err)
	}
	br.mu.Lock()
	pending := br.pendingHandoff
	br.mu.Unlock()
	if pending == nil || pending.text != "第二句" {
		t.Fatalf("pending=%v", pending)
	}
	hooks.mu.Lock()
	if len(hooks.ingest) != 1 {
		hooks.mu.Unlock()
		t.Fatalf("ingest count=%d", len(hooks.ingest))
	}
	hooks.mu.Unlock()
}

func TestOmniToolReplyUsesToolOutput(t *testing.T) {
	hooks := &fakeHooks{runID: "run-t"}
	h := NewHub(hooks)
	br := newBridge(h, "s1", "u1", Config{BaseURL: "wss://x"}, hooks)
	up := &fakeUp{}
	br.up = up
	h.byID["s1"] = br

	if err := h.RequestHandoffTool(context.Background(), "s1", "查天气", "call-9"); err != nil {
		t.Fatal(err)
	}
	h.SpeakHandoffReply("s1", "晴天", "run-t")
	up.mu.Lock()
	defer up.mu.Unlock()
	if len(up.spoken) != 0 {
		t.Fatalf("omni tool should not SpeakText: %v", up.spoken)
	}
	if len(up.askDone) != 1 || up.askDone[0] != "call-9|查天气|晴天" {
		t.Fatalf("askDone=%v", up.askDone)
	}
	if len(up.toolOut) != 1 || up.toolOut[0] != "call-9:晴天" {
		t.Fatalf("toolOut=%v", up.toolOut)
	}
}

func TestParseAskBotRequest(t *testing.T) {
	if got := parseAskBotRequest(`{"request":"打开灯"}`); got != "打开灯" {
		t.Fatal(got)
	}
	if got := parseAskBotRequest(`plain`); got != "plain" {
		t.Fatal(got)
	}
}
