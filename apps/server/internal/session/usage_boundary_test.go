package session

import (
	"testing"

	"autoai/agent/internal/common/wsx"
)

func TestLatestTurnBoundarySessionUsage(t *testing.T) {
	envelopes := []wsx.Envelope{
		{
			Type: "item.completed",
			Data: map[string]any{
				"sessionUsage": map[string]any{
					"totalTokens":         0,
					"inputTokens":         0,
					"outputTokens":        0,
					"cacheReadTokens":     0,
					"cacheCreationTokens": 0,
					"activeDurationMs":    0,
					"apiDurationMs":       0,
					"toolDurationMs":      0,
				},
			},
		},
		{
			Type: "turn.terminal",
			Data: map[string]any{
				"status": "resolved",
				"sessionUsage": map[string]any{
					"totalTokens":         100,
					"inputTokens":         80,
					"outputTokens":        20,
					"cacheReadTokens":     0,
					"cacheCreationTokens": 0,
					"activeDurationMs":    5000,
					"apiDurationMs":       4500,
					"toolDurationMs":      500,
				},
			},
		},
	}
	usage := latestTurnBoundarySessionUsage(envelopes)
	if usage == nil {
		t.Fatal("expected turn boundary usage")
	}
	if usage["totalTokens"] != 100 {
		t.Fatalf("expected totalTokens=100, got %+v", usage["totalTokens"])
	}
	if usage["activeDurationMs"] != 5000 {
		t.Fatalf("expected activeDurationMs=5000, got %+v", usage["activeDurationMs"])
	}
}

func TestLatestTurnBoundarySessionUsageIgnoresDeltaSnapshots(t *testing.T) {
	envelopes := []wsx.Envelope{
		{
			Type: "turn.terminal",
			Data: map[string]any{"status": "resolved"},
		},
		{
			Type: "item.completed",
			Data: map[string]any{
				"sessionUsage": map[string]any{
					"totalTokens":         999,
					"inputTokens":         900,
					"outputTokens":        99,
					"cacheReadTokens":     0,
					"cacheCreationTokens": 0,
					"activeDurationMs":    0,
					"apiDurationMs":       0,
					"toolDurationMs":      0,
				},
			},
		},
	}
	if usage := latestTurnBoundarySessionUsage(envelopes); usage != nil {
		t.Fatalf("expected nil without turn boundary sessionUsage, got %+v", usage)
	}
}
