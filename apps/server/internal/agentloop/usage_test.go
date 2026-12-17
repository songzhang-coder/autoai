package agentloop

import (
	"testing"
	"time"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/kernel"
)

func TestAddUsageEmitsCamelCaseSessionUsage(t *testing.T) {
	s := &Session{sessionUsage: map[string]any{"inputTokens": 10, "outputTokens": 2}}
	s.addUsage(llm.Usage{InputTokens: 5, OutputTokens: 3})
	usage := s.sessionUsageForEmit()
	if usage == nil {
		t.Fatal("expected usage snapshot")
	}
	if usage["inputTokens"] != 15 {
		t.Fatalf("inputTokens=%v want 15", usage["inputTokens"])
	}
	if usage["outputTokens"] != 5 {
		t.Fatalf("outputTokens=%v want 5", usage["outputTokens"])
	}
	if usage["totalTokens"] != 20 {
		t.Fatalf("totalTokens=%v want 20", usage["totalTokens"])
	}
}

func TestAddUsageAccumulatesCacheTokens(t *testing.T) {
	s := &Session{sessionUsage: emptySessionUsage()}
	s.addUsage(llm.Usage{InputTokens: 100, OutputTokens: 10, CacheReadTokens: 80, CacheCreationTokens: 20})
	s.addUsage(llm.Usage{InputTokens: 50, OutputTokens: 5, CacheReadTokens: 40})
	usage := s.sessionUsageForEmit()
	if usage["cacheReadTokens"] != 120 {
		t.Fatalf("cacheReadTokens=%v want 120", usage["cacheReadTokens"])
	}
	if usage["cacheCreationTokens"] != 20 {
		t.Fatalf("cacheCreationTokens=%v want 20", usage["cacheCreationTokens"])
	}
	if usage["totalTokens"] != 100+10+50+5+120+20 {
		t.Fatalf("totalTokens=%v", usage["totalTokens"])
	}
}

func TestSessionUsageForEmitSkipsZero(t *testing.T) {
	s := &Session{sessionUsage: emptySessionUsage()}
	if got := s.sessionUsageForEmit(); got != nil {
		t.Fatalf("expected nil for zero usage, got %+v", got)
	}
}

func TestContextUsageForEmit(t *testing.T) {
	s := &Session{
		lastAPIInputTokens: 25_000,
	}
	s.cfg.Store(&runtimeConfig{env: map[string]string{"AGENTLOOP_CONTEXT_WINDOW": "100000"}})
	s.SetCompactPolicy(kernel.CompactBot)
	usage := s.contextUsageForEmit()
	if usage == nil {
		t.Fatal("expected contextUsage")
	}
	if usage["totalTokens"] != 25_000 {
		t.Fatalf("totalTokens=%v", usage["totalTokens"])
	}
	if usage["rawMaxTokens"] != kernel.BotCompactTokens {
		t.Fatalf("rawMaxTokens=%v want %d", usage["rawMaxTokens"], kernel.BotCompactTokens)
	}
	if _, ok := usage["percentage"].(float64); !ok {
		t.Fatalf("percentage type=%T val=%v", usage["percentage"], usage["percentage"])
	}
	s.SetCompactPolicy(kernel.CompactNormal)
	usage = s.contextUsageForEmit()
	if usage["rawMaxTokens"] != 100_000 {
		t.Fatalf("normal rawMaxTokens=%v want 100000", usage["rawMaxTokens"])
	}
}

func TestAddDurationMsPerLoopAccumulates(t *testing.T) {
	s := &Session{sessionUsage: emptySessionUsage()}
	s.addDurationMs(1200, 0)
	s.addDurationMs(0, 800)
	s.addDurationMs(500, 200)
	if intFromUsage(s.sessionUsage["apiDurationMs"]) != 1700 {
		t.Fatalf("apiDurationMs=%v want 1700", s.sessionUsage["apiDurationMs"])
	}
	if intFromUsage(s.sessionUsage["toolDurationMs"]) != 1000 {
		t.Fatalf("toolDurationMs=%v want 1000", s.sessionUsage["toolDurationMs"])
	}
	if intFromUsage(s.sessionUsage["activeDurationMs"]) != 2700 {
		t.Fatalf("activeDurationMs=%v want 2700", s.sessionUsage["activeDurationMs"])
	}
}

func TestFlushTimingSegmentByKind(t *testing.T) {
	s := &Session{sessionUsage: emptySessionUsage()}
	s.beginTiming("tool")
	s.timingStartedAt = time.Now().Add(-800 * time.Millisecond)
	s.flushTimingSegment(0, 0)
	if intFromUsage(s.sessionUsage["toolDurationMs"]) < 500 {
		t.Fatalf("toolDurationMs=%v", s.sessionUsage["toolDurationMs"])
	}
	if intFromUsage(s.sessionUsage["apiDurationMs"]) != 0 {
		t.Fatalf("api should stay 0, got %v", s.sessionUsage["apiDurationMs"])
	}
}

func TestSessionUsageForEmitIncludesLiveElapsed(t *testing.T) {
	s := &Session{
		sessionUsage: map[string]any{
			"totalTokens":      10,
			"inputTokens":      10,
			"outputTokens":     0,
			"activeDurationMs": 100,
			"apiDurationMs":    100,
		},
		timingStartedAt: time.Now().Add(-500 * time.Millisecond),
		timingKind:      "api",
	}
	usage := s.sessionUsageForEmit()
	active := usage["activeDurationMs"].(int)
	if active < 400 {
		t.Fatalf("live activeDurationMs=%d, want >= 400", active)
	}
	if intFromUsage(s.sessionUsage["activeDurationMs"]) != 100 {
		t.Fatalf("persisted duration mutated")
	}
}

func TestEmitProgressIncludesContextUsage(t *testing.T) {
	var got []Event
	s := &Session{
		sink:               func(ev Event) error { got = append(got, ev); return nil },
		lastAPIInputTokens: 20_000,
	}
	s.cfg.Store(&runtimeConfig{env: map[string]string{"AGENTLOOP_CONTEXT_WINDOW": "100000"}})
	s.SetCompactPolicy(kernel.CompactBot)
	if err := s.emitProgress("thinking", "", ""); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Type != "turn.progress" {
		t.Fatalf("got %+v", got)
	}
	cu, ok := got[0].Data["contextUsage"].(map[string]any)
	if !ok {
		t.Fatal("query.progress missing contextUsage")
	}
	if cu["totalTokens"] != 20_000 {
		t.Fatalf("totalTokens=%v", cu["totalTokens"])
	}
	if cu["rawMaxTokens"] != kernel.BotCompactTokens {
		t.Fatalf("rawMaxTokens=%v want %d", cu["rawMaxTokens"], kernel.BotCompactTokens)
	}
	pct, ok := cu["percentage"].(float64)
	if !ok || pct <= 0 {
		t.Fatalf("percentage=%v", cu["percentage"])
	}
}
