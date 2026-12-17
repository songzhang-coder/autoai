package channel

import (
	"context"
	"errors"
	"testing"
	"time"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/kernel"
)

func TestSteerInactiveWhenAskEndedPreferNewTurn(t *testing.T) {
	sid, user := "sess-sleep-steer", "u-sleep-steer"
	m, proc := busyCursorManager(t, sid, user)
	life := &recordingLife{assistant: true}
	m.SetAssistantLife(life)
	m.mu.Lock()
	m.askEndedTurn = map[string]bool{sid: true}
	m.mu.Unlock()

	runID, err := m.startPromptItem(context.Background(), PromptItem{
		UserID:      user,
		SessionID:   sid,
		ChannelType: app.ChannelWeb,
		Text:        "ipv46的需求呢 为什么不包含",
	})
	if err != nil {
		t.Fatalf("startPromptItem: %v", err)
	}
	if runID != "" {
		t.Fatalf("must queue rather than open run while latch held: %q", runID)
	}
	if got := proc.steered(); len(got) != 0 {
		t.Fatalf("must not Steer into dying turn, steered=%v", got)
	}
	if m.pendingSteerCount(sid) != 1 {
		t.Fatalf("pending=%d want 1", m.pendingSteerCount(sid))
	}
}

func TestSteerAcceptedClearsAskEndedAndReplaysIfModelSilent(t *testing.T) {
	sid, user := "sess-steer-replay", "u-steer-replay"
	m, _ := busyCursorManager(t, sid, user)
	life := &recordingLife{assistant: true}
	m.SetAssistantLife(life)
	m.noteSteerAccepted(sid, "ipv46的需求呢 为什么不包含")
	if m.peekAskEndedTurn(sid) {
		t.Fatal("steer must clear askEnded")
	}
	if got := m.takeUnconsumedSteer(sid); got != "ipv46的需求呢 为什么不包含" {
		t.Fatalf("unconsumed=%q", got)
	}
	if got := m.takeUnconsumedSteer(sid); got != "" {
		t.Fatalf("second take=%q", got)
	}

	m.noteSteerAccepted(sid, "再问一次")
	m.markSteerSeenModel(sid)
	if got := m.takeUnconsumedSteer(sid); got != "" {
		t.Fatalf("consumed steer must stay empty, got %q", got)
	}
}

func TestSessionSleepThenSteerQueuesInsteadOfDyingPrompt(t *testing.T) {
	sid, user := "sess-sleep-then-steer", "u1"
	cancelled := make(chan struct{})
	m, proc := busyCursorManager(t, sid, user)
	life := &recordingLife{assistant: true}
	m.SetAssistantLife(life)
	m.promptCancels[sid] = func() { close(cancelled) }

	res, err := m.EmitEvent(context.Background(), sid, app.EventRequest{
		Event:   kernel.EventSessionSleep,
		Payload: map[string]any{"seconds": 60.0, "text": "等人"},
	})
	if err != nil || res.Delivered != 1 {
		t.Fatalf("sleep=%+v err=%v", res, err)
	}
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("sleep should cancel")
	}
	if !m.peekAskEndedTurn(sid) {
		t.Fatal("askEnded should be set")
	}

	_, err = m.startPromptItem(context.Background(), PromptItem{
		UserID:      user,
		SessionID:   sid,
		ChannelType: app.ChannelWeb,
		Text:        "ipv46的需求呢 为什么不包含",
	})
	if err != nil && !errors.Is(err, errSessionBusy) {
		t.Fatalf("err=%v", err)
	}
	if got := proc.steered(); len(got) != 0 {
		t.Fatalf("dying turn must not accept Steer: %v", got)
	}
	if m.pendingSteerCount(sid) != 1 {
		t.Fatalf("pending=%d", m.pendingSteerCount(sid))
	}
}
