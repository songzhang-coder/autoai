package channel

import (
	"testing"

	"autoai/agent/internal/common/app"
)

func TestInterruptAllRunningEmpty(t *testing.T) {
	t.Parallel()
	m := &Manager{
		sessionRuntime: map[string]sessionTurnRuntime{},
		backends:       map[string]sessionBackend{},
	}
	m.InterruptAllRunning("")
}

func TestRunningSessionOwnersUsesActiveTurn(t *testing.T) {
	t.Parallel()
	m := &Manager{
		sessionRuntime: map[string]sessionTurnRuntime{
			"s1": {Phase: "executing_tools"},
		},
		backends:         map[string]sessionBackend{"idle-bot": nil},
		activePromptJobs: map[string]string{"s2": "run-2"},
		sessions: map[string]app.SessionAttachResult{
			"s1":       {SessionID: "s1", UserID: "u1"},
			"s2":       {SessionID: "s2", UserID: "u2"},
			"idle-bot": {SessionID: "idle-bot", UserID: "u3"},
		},
	}
	got := m.runningSessionOwners()
	if got["s1"] != "u1" || got["s2"] != "u2" {
		t.Fatalf("owners=%v", got)
	}
	if _, ok := got["idle-bot"]; ok {
		t.Fatalf("idle keepalive listed: %v", got)
	}
}
