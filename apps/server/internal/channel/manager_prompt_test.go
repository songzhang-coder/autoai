package channel

import "testing"

// allowQueuedProgress 是 prompt 拆分后独立维护的节流判断：迟到的 queued 不能盖住已开始的阶段。
func TestAllowQueuedProgress(t *testing.T) {
	m := &Manager{sessionRuntime: map[string]sessionTurnRuntime{}}
	if !m.allowQueuedProgress("s1") {
		t.Fatal("empty phase should allow queued progress")
	}
	for _, phase := range []string{"queued", queryProgressPhaseWaitingBackground} {
		m.sessionRuntime["s1"] = sessionTurnRuntime{Phase: phase}
		if !m.allowQueuedProgress("s1") {
			t.Fatalf("phase %q should allow queued progress", phase)
		}
	}
	for _, phase := range []string{"running", "loading_context"} {
		m.sessionRuntime["s1"] = sessionTurnRuntime{Phase: phase}
		if m.allowQueuedProgress("s1") {
			t.Fatalf("phase %q must not be overwritten by queued progress", phase)
		}
	}
}
