package agentloop

import (
	"context"
	"testing"
	"time"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/runner"
)

func TestBotServeParkThenInbox(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "bot-serve-park",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer: &fakeStreamer{events: [][]llm.StreamEvent{
			{{Kind: "text_delta", Text: "hello"}, {Kind: "stop", StopReason: "end_turn"}},
			{{Kind: "text_delta", Text: "again"}, {Kind: "stop", StopReason: "end_turn"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	inbox := make(chan BotInput, 4)
	inbox <- BotInput{Text: "first", Beat: ""}

	parkCh := make(chan time.Time, 2)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- s.BotServe(ctx, inbox, BotServeHooks{
			AfterTurn: func(context.Context, string) (time.Time, string, error) {
				until := time.Now().Add(2 * time.Hour)
				parkCh <- until
				return until, "wake", nil
			},
		}, func(Event) error { return nil })
	}()

	select {
	case until := <-parkCh:
		if until.Before(time.Now().Add(time.Hour)) {
			t.Fatalf("park until too soon: %v", until)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("first turn timeout")
	}

	inbox <- BotInput{Text: "wake early", Beat: "wake"}
	select {
	case <-parkCh:
	case <-time.After(2 * time.Second):
		t.Fatal("second turn timeout")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil && err != context.Canceled {
			t.Fatalf("serve exit: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serve did not stop")
	}
}

func TestBotServeAlarmWake(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "bot-serve-alarm",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer: &fakeStreamer{events: [][]llm.StreamEvent{
			{{Kind: "text_delta", Text: "one"}, {Kind: "stop", StopReason: "end_turn"}},
			{{Kind: "text_delta", Text: "alarm"}, {Kind: "stop", StopReason: "end_turn"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	inbox := make(chan BotInput, 2)
	inbox <- BotInput{Text: "start"}

	turns := 0
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- s.BotServe(ctx, inbox, BotServeHooks{
			AfterTurn: func(_ context.Context, beat string) (time.Time, string, error) {
				turns++
				if turns == 1 {
					return time.Now().Add(30 * time.Millisecond), "wake", nil
				}
				if beat != "wake" {
					t.Errorf("alarm beat=%q want wake", beat)
				}
				cancel()
				return time.Time{}, "", nil
			},
		}, func(Event) error { return nil })
	}()

	select {
	case err := <-done:
		if err != nil && err != context.Canceled {
			t.Fatalf("serve: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("alarm wake timeout")
	}
	if turns < 2 {
		t.Fatalf("turns=%d", turns)
	}
}
