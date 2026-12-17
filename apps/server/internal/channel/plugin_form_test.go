package channel

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestStartPromptItemBusyWhileTurnEnding(t *testing.T) {
	m := &Manager{activePromptJobs: map[string]string{"s1": "old"}}
	// 带 Beat 的续接在门闩被占时返回忙；无 Beat 会改走 Steer 队列。
	_, err := m.startPromptItem(context.Background(), PromptItem{
		UserID: "u1", SessionID: "s1", ChannelType: "scheduled", Text: "answer", Beat: "form_continue",
	})
	if !errors.Is(err, errSessionBusy) {
		t.Fatalf("err=%v", err)
	}
}

func TestStartPromptWhenIdleAfterTimedOutTurn(t *testing.T) {
	m := &Manager{
		activePromptJobs: map[string]string{"s1": "old"},
		seq:              map[string]int{},
		sessionRuntime:   map[string]sessionTurnRuntime{},
	}
	go func() {
		time.Sleep(40 * time.Millisecond)
		m.endPromptJob("s1", "old")
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	id, err := m.startPromptWhenIdle(ctx, PromptItem{
		UserID: "u1", SessionID: "s1", ChannelType: "scheduled", Text: "answer", Beat: "form_continue",
	})
	if err != nil {
		t.Fatal(err)
	}
	if id == "" {
		t.Fatal("empty run id")
	}
}
