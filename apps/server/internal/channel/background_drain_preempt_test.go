package channel

import (
	"context"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/common/wsx"
)

func TestIsWaitingBackgroundDrain(t *testing.T) {
	m := &Manager{sessionRuntime: make(map[string]sessionTurnRuntime)}
	sid := "sess-bg-drain"
	if m.isWaitingBackgroundDrain(sid) {
		t.Fatal("empty runtime should not be waiting_background")
	}
	m.sessionRuntime[sid] = sessionTurnRuntime{
		Phase:   "calling_model",
		Updated: time.Now().UTC(),
	}
	if m.isWaitingBackgroundDrain(sid) {
		t.Fatal("calling_model must not preempt")
	}
	m.sessionRuntime[sid] = sessionTurnRuntime{
		Phase:   queryProgressPhaseWaitingBackground,
		Updated: time.Now().UTC(),
	}
	if !m.isWaitingBackgroundDrain(sid) {
		t.Fatal("waiting_background should preempt")
	}
}

func TestPreemptBackgroundDrain_CancelsPrompt(t *testing.T) {
	m := &Manager{promptCancels: make(map[string]context.CancelFunc)}
	sid := "sess-preempt"
	cancelled := false
	m.registerPromptCancel(sid, func() { cancelled = true })
	m.preemptBackgroundDrain(sid)
	if !cancelled {
		t.Fatal("preemptBackgroundDrain should cancel active prompt")
	}
}

func TestTrackTurnRuntime_WaitingBackgroundKeepsRunning(t *testing.T) {
	m := &Manager{sessionRuntime: make(map[string]sessionTurnRuntime)}
	sid := "sess-track-bg"
	m.trackTurnRuntime(sid, queryProgressEnvelope(sid, queryProgressPhaseWaitingBackground))
	running, phase, _, _, _ := m.SessionTurnRuntimeSnapshot(sid)
	if !running || phase != queryProgressPhaseWaitingBackground {
		t.Fatalf("running=%v phase=%q want waiting_background", running, phase)
	}
	m.trackTurnRuntime(sid, queryProgressEnvelope(sid, "idle"))
	running, _, _, _, _ = m.SessionTurnRuntimeSnapshot(sid)
	if running {
		t.Fatal("idle should clear turn runtime")
	}
}

func TestTrackTurnRuntime_QueuedAndLoadingContextStayRunning(t *testing.T) {
	m := &Manager{sessionRuntime: make(map[string]sessionTurnRuntime)}
	sid := "sess-track-queue"
	m.trackTurnRuntime(sid, queryProgressEnvelope(sid, "queued"))
	running, phase, _, _, _ := m.SessionTurnRuntimeSnapshot(sid)
	if !running || phase != "queued" {
		t.Fatalf("queued: running=%v phase=%q", running, phase)
	}
	m.trackTurnRuntime(sid, queryProgressEnvelope(sid, "loading_context"))
	running, phase, _, _, _ = m.SessionTurnRuntimeSnapshot(sid)
	if !running || phase != "loading_context" {
		t.Fatalf("loading_context: running=%v phase=%q", running, phase)
	}
}

func newQueryProgressManager() *Manager {
	return &Manager{
		sessionRuntime:   make(map[string]sessionTurnRuntime),
		seq:              make(map[string]int),
		activePromptJobs: make(map[string]string),
	}
}

func TestPushQueryProgress_LateQueuedDoesNotOverwriteLoadingContext(t *testing.T) {
	m := newQueryProgressManager()
	sid := "sess-late-queued"
	m.pushQueryProgress(sid, "agent", "loading_context")
	m.pushQueryProgress(sid, "agent", "queued")
	_, phase, _, _, _ := m.SessionTurnRuntimeSnapshot(sid)
	if phase != "loading_context" {
		t.Fatalf("late queued overwrote phase=%q", phase)
	}
}

func TestPushQueryProgress_IdleClearsPluginProgress(t *testing.T) {
	m := newQueryProgressManager()
	sid := "sess-intro-idle"
	m.pushQueryProgress(sid, "u1", "loading_context", "执行插件 alpha · onTurnEnded")
	running, _, tool, _, _ := m.SessionTurnRuntimeSnapshot(sid)
	if !running || tool != "执行插件 alpha · onTurnEnded" {
		t.Fatalf("running=%v tool=%q", running, tool)
	}
	m.pushQueryProgress(sid, "u1", "idle")
	running, _, _, _, _ = m.SessionTurnRuntimeSnapshot(sid)
	if running {
		t.Fatal("idle after plugin onTurnEnded should clear the status line")
	}
}

func TestPushQueryProgress_QueuedReplacesWaitingBackground(t *testing.T) {
	m := newQueryProgressManager()
	sid := "sess-preempt-queued"
	m.pushQueryProgress(sid, "agent", queryProgressPhaseWaitingBackground)
	m.pushQueryProgress(sid, "agent", "queued")
	_, phase, _, _, _ := m.SessionTurnRuntimeSnapshot(sid)
	if phase != "queued" {
		t.Fatalf("queued should replace waiting_background, got %q", phase)
	}
}

func TestTrackTurnRuntime_PreservesPhaseStartedAt(t *testing.T) {
	m := newQueryProgressManager()
	sid := "sess-phase-clock"
	first := queryProgressEnvelope(sid, "thinking")
	m.trackTurnRuntime(sid, first)
	_, _, _, _, started := m.SessionTurnRuntimeSnapshot(sid)
	if started.IsZero() {
		t.Fatal("first progress should stamp startedAt")
	}
	got, _ := first.Data.(map[string]any)["startedAt"].(string)
	if strings.TrimSpace(got) == "" {
		t.Fatal("envelope should carry startedAt")
	}
	time.Sleep(20 * time.Millisecond)
	second := queryProgressEnvelope(sid, "thinking")
	m.trackTurnRuntime(sid, second)
	_, _, _, _, again := m.SessionTurnRuntimeSnapshot(sid)
	if !again.Equal(started) {
		t.Fatalf("same phase startedAt moved: %v -> %v", started, again)
	}
	if second.Data.(map[string]any)["startedAt"] != first.Data.(map[string]any)["startedAt"] {
		t.Fatalf("repeat progress should reuse startedAt")
	}
	third := queryProgressEnvelope(sid, "calling_model")
	m.trackTurnRuntime(sid, third)
	_, _, _, _, next := m.SessionTurnRuntimeSnapshot(sid)
	if !next.After(started) {
		t.Fatalf("phase change should refresh startedAt")
	}
}

func TestSessionHasActivePromptJob(t *testing.T) {
	m := newQueryProgressManager()
	sid := "sess-busy"
	if m.sessionHasActivePromptJob(sid) {
		t.Fatal("empty jobs should not be busy")
	}
	m.activePromptJobs[sid] = "q-1"
	if !m.sessionHasActivePromptJob(sid) {
		t.Fatal("active prompt job should be busy")
	}
}

func queryProgressEnvelope(sessionID, phase string) wsx.Envelope {
	return wsx.Envelope{
		SessionID: sessionID,
		RunID:     "main",
		Type:      "turn.progress",
		Data:      map[string]any{"phase": phase},
	}
}
