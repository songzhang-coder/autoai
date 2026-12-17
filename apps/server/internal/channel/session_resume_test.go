package channel

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/wsx"
)

func TestRecoverableResumeKind(t *testing.T) {
	t.Parallel()
	if _, ok := recoverableResumeKind(nil); ok {
		t.Fatal("nil")
	}
	if _, ok := recoverableResumeKind(context.Canceled); ok {
		t.Fatal("user cancel")
	}
	if _, ok := recoverableResumeKind(llm.ErrPromptTooLong); ok {
		t.Fatal("prompt too long")
	}
	if kind, ok := recoverableResumeKind(llm.ErrRateLimited); !ok || kind != "rate_limited" {
		t.Fatalf("rate=%q ok=%v", kind, ok)
	}
	if kind, ok := recoverableResumeKind(context.DeadlineExceeded); !ok || kind != "timeout" {
		t.Fatalf("timeout=%q ok=%v", kind, ok)
	}
	if _, ok := recoverableResumeKind(errors.New("upstream 500")); ok {
		t.Fatal("generic error must not resume")
	}
	if _, ok := recoverableResumeKind(errors.New("response.cancel requires an active response")); ok {
		t.Fatal("cancel protocol error must not resume")
	}
	if _, ok := recoverableResumeKind(errors.New("write tcp: broken pipe")); ok {
		t.Fatal("broken pipe must not resume")
	}
	if kind, ok := recoverableResumeKind(errors.New("RetriableError: [unavailable] HTTP 503")); !ok || kind != "unavailable" {
		t.Fatalf("503=%q ok=%v", kind, ok)
	}
	if kind, ok := recoverableResumeKind(errors.New("RetriableError: [aborted] socket hang up")); !ok || kind != "unavailable" {
		t.Fatalf("aborted=%q ok=%v", kind, ok)
	}
	if kind, ok := recoverableResumeKind(llm.ErrUnavailable); !ok || kind != "unavailable" {
		t.Fatalf("sentinel=%q ok=%v", kind, ok)
	}
	if _, ok := recoverableResumeKind(errors.New("cursor API key exchange failed (401): Invalid User API Key")); ok {
		t.Fatal("invalid api key must not resume")
	}
	if _, ok := recoverableResumeKind(errors.New("上游 Realtime 服务异常（stage 2 has no live replica）：检查 omni 节点")); ok {
		t.Fatal("omni replica down must not resume")
	}
}

func TestConcludeCursorPromptFromAssistantText(t *testing.T) {
	m := &Manager{turnStreams: map[string]*turnStreamState{}, promptAssistantText: map[string]string{}}
	m.mu.Lock()
	m.appendACPAssistantChunkLocked("s1", "\n\nError: RetriableError: [unavailable] HTTP 503")
	m.mu.Unlock()
	err := m.concludeCursorPrompt("s1", nil)
	if !isUnavailableError(err) {
		t.Fatalf("err=%v", err)
	}
	if m.concludeCursorPrompt("s1", nil) != nil {
		t.Fatal("assistant text should clear after conclude")
	}
}

func TestConcludeCursorPromptOverStopReasonError(t *testing.T) {
	m := &Manager{turnStreams: map[string]*turnStreamState{}, promptAssistantText: map[string]string{}}
	m.mu.Lock()
	m.appendACPAssistantChunkLocked("s1", "Error: RetriableError: [aborted] socket hang up")
	m.mu.Unlock()
	err := m.concludeCursorPrompt("s1", errors.New("stopReason: error"))
	if !isUnavailableError(err) {
		t.Fatalf("want unavailable, got %v", err)
	}
	kind, ok := recoverableResumeKind(err)
	if !ok || kind != "unavailable" {
		t.Fatalf("kind=%q ok=%v", kind, ok)
	}
}

func TestConcludeCursorPromptKeepsUserCancel(t *testing.T) {
	m := &Manager{turnStreams: map[string]*turnStreamState{}, promptAssistantText: map[string]string{}}
	m.mu.Lock()
	m.appendACPAssistantChunkLocked("s1", "Error: RetriableError: [aborted] socket hang up")
	m.mu.Unlock()
	err := m.concludeCursorPrompt("s1", context.Canceled)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want cancel, got %v", err)
	}
}

// end_turn 合成终态会 reset turnStreams；正文在 promptAssistantText，conclude 仍能判定。
func TestConcludeCursorPromptSurvivesEndTurnReset(t *testing.T) {
	m := &Manager{turnStreams: map[string]*turnStreamState{}, promptAssistantText: map[string]string{}}
	m.mu.Lock()
	m.appendACPAssistantChunkLocked("s1", "\n\nError: RetriableError: [unavailable] HTTP 503")
	m.mu.Unlock()
	m.resetPromptTurnStream("s1")
	err := m.concludeCursorPrompt("s1", nil)
	if !isUnavailableError(err) {
		t.Fatalf("want unavailable after end_turn reset, got %v", err)
	}
	kind, ok := recoverableResumeKind(err)
	if !ok || kind != "unavailable" {
		t.Fatalf("kind=%q ok=%v", kind, ok)
	}
}

func TestAcpTerminalFromStopMarksUnavailableFailed(t *testing.T) {
	t.Parallel()
	status, reason := acpTerminalFromStop("end_turn", "Error: RetriableError: [unavailable] HTTP 503", false)
	if status != "failed" || reason == "" {
		t.Fatalf("status=%q reason=%q", status, reason)
	}
	status, reason = acpTerminalFromStop("end_turn", "ok done", false)
	if status != "resolved" || reason != "" {
		t.Fatalf("normal end_turn status=%q reason=%q", status, reason)
	}
}

func TestUnavailableResumeKeepsRetrying(t *testing.T) {
	m := &Manager{resumeAttempts: map[string]int{}}
	for i := 1; i <= maxResumeAttempts+2; i++ {
		delay, ok := m.prepareRecoverableResume("s1", llm.ErrUnavailable)
		if !ok || delay <= 0 {
			t.Fatalf("attempt %d delay=%v ok=%v", i, delay, ok)
		}
	}
}

func TestResumeBackoff(t *testing.T) {
	t.Parallel()
	if resumeBackoff(1) != 5*time.Second || resumeBackoff(2) != 15*time.Second || resumeBackoff(3) != 45*time.Second {
		t.Fatalf("backoff 1=%v 2=%v 3=%v", resumeBackoff(1), resumeBackoff(2), resumeBackoff(3))
	}
}

func TestTakeResumeAttemptBudget(t *testing.T) {
	t.Parallel()
	m := &Manager{resumeAttempts: map[string]int{}}
	for i := 1; i <= maxResumeAttempts; i++ {
		n, ok := m.takeResumeAttempt("s1")
		if !ok || n != i {
			t.Fatalf("attempt %d: n=%d ok=%v", i, n, ok)
		}
	}
	if _, ok := m.takeResumeAttempt("s1"); ok {
		t.Fatal("budget must be exhausted")
	}
	m.clearResumeAttempts("s1")
	if n, ok := m.takeResumeAttempt("s1"); !ok || n != 1 {
		t.Fatalf("after clear n=%d ok=%v", n, ok)
	}
}

func TestStoppedSinceAfterUserStop(t *testing.T) {
	t.Parallel()
	m := &Manager{}
	start := m.currentUserStopGen("s1")
	if m.stoppedSince("s1", start) {
		t.Fatal("fresh session")
	}
	m.bumpUserStop("s1")
	if !m.stoppedSince("s1", start) {
		t.Fatal("stop must change gen")
	}
	next := m.currentUserStopGen("s1")
	if m.stoppedSince("s1", next) {
		t.Fatal("the next turn after stop starts from the new gen")
	}
}

func TestStopSessionTurnDropsPlanExecute(t *testing.T) {
	t.Parallel()
	m := &Manager{
		pendingPlanExecute: map[string]struct{}{"s1": {}},
		sessions:           map[string]app.SessionAttachResult{},
		seq:                map[string]int{},
	}
	start := m.currentUserStopGen("s1")
	m.stopSessionTurn("s1", "u1", "abort", "aborted by user")
	if _, ok := m.pendingPlanExecute["s1"]; ok {
		t.Fatal("pending plan must be dropped")
	}
	if !m.stoppedSince("s1", start) {
		t.Fatal("abort must bump stop gen")
	}
}

func TestStartResumeTurnSkipsAfterUserStop(t *testing.T) {
	t.Parallel()
	m := &Manager{activePromptJobs: map[string]string{}}
	start := m.currentUserStopGen("s1")
	m.bumpUserStop("s1")
	id, err := m.startResumeTurnFrom(context.Background(), "s1", "u1", start)
	if err != nil || id != "" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	if m.sessionHasActivePromptJob("s1") {
		t.Fatal("resume must not start")
	}
}

func TestShutdownStopLeavesStopGen(t *testing.T) {
	t.Parallel()
	m := &Manager{
		sessions: map[string]app.SessionAttachResult{},
		seq:      map[string]int{},
	}
	start := m.currentUserStopGen("s1")
	m.stopSessionTurn("s1", "u1", "shutdown", shutdownResumeHint)
	if m.stoppedSince("s1", start) {
		t.Fatal("shutdown keeps stop gen so restart can resume")
	}
}

func TestInterruptAllRunningKeepsRunningWithoutSessionError(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var types []string
	var lastDetail string
	m := &Manager{
		sessionRuntime: map[string]sessionTurnRuntime{"s1": {Phase: "calling_model"}},
		sessions:       map[string]app.SessionAttachResult{"s1": {SessionID: "s1", UserID: "u1"}},
		seq:            map[string]int{},
		channelConns:   map[string]*channelConnection{},
	}
	connID, err := m.RegisterChannelConnection(context.Background(), app.ChannelConnectionRequest{
		UserID:  "u1",
		Channel: app.ChannelWeb,
		Push: func(env wsx.Envelope) error {
			mu.Lock()
			types = append(types, env.Type)
			if env.Type == "turn.progress" {
				if data, ok := env.Data.(map[string]any); ok {
					if name, _ := data["toolName"].(string); name != "" {
						lastDetail = name
					}
				}
			}
			mu.Unlock()
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m.ListenChannelSession("s1", connID)
	m.InterruptAllRunning("")
	mu.Lock()
	defer mu.Unlock()
	for _, typ := range types {
		if typ == "session.error" {
			t.Fatalf("shutdown must not persist session.error: %v", types)
		}
	}
	if lastDetail != shutdownResumeHint {
		t.Fatalf("progress detail=%q types=%v", lastDetail, types)
	}
}
