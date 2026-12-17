package session

import (
	"testing"

	"autoai/agent/internal/common/wsx"
)

func TestLatestTurnBoundarySessionUsagePrefersLatest(t *testing.T) {
	envelopes := []wsx.Envelope{
		{
			Type: "item.completed",
			Data: map[string]any{
				"sessionUsage": map[string]any{
					"totalTokens":         10,
					"inputTokens":         6,
					"outputTokens":        4,
					"cacheReadTokens":     0,
					"cacheCreationTokens": 0,
					"activeDurationMs":    1000,
					"apiDurationMs":       800,
					"toolDurationMs":      200,
				},
			},
		},
		{
			Type: "session.meta",
			Data: map[string]any{
				"sessionUsage": map[string]any{
					"totalTokens":         42,
					"inputTokens":         20,
					"outputTokens":        22,
					"cacheReadTokens":     0,
					"cacheCreationTokens": 0,
					"activeDurationMs":    5000,
					"apiDurationMs":       4000,
					"toolDurationMs":      1000,
				},
			},
		},
	}
	usage := latestTurnBoundarySessionUsage(envelopes)
	if usage == nil {
		t.Fatal("expected session usage")
	}
	if usage["totalTokens"] != 42 {
		t.Fatalf("totalTokens = %v, want 42", usage["totalTokens"])
	}
	if usage["activeDurationMs"] != 5000 {
		t.Fatalf("activeDurationMs = %v, want 5000", usage["activeDurationMs"])
	}
}

func TestComputeSessionUsageFromMessagesDedupesAssistantIDs(t *testing.T) {
	usage := computeSessionUsageFromMessages([]map[string]any{
		{
			"type": "assistant",
			"message": map[string]any{
				"id":    "resp-1",
				"model": "claude",
				"usage": map[string]any{
					"input_tokens":  100,
					"output_tokens": 20,
				},
			},
		},
		{
			"type": "assistant",
			"message": map[string]any{
				"id":    "resp-1",
				"model": "claude",
				"usage": map[string]any{
					"input_tokens":  999,
					"output_tokens": 999,
				},
			},
		},
		{
			"type": "assistant",
			"message": map[string]any{
				"id":    "resp-2",
				"model": "claude",
				"usage": map[string]any{
					"input_tokens":                10,
					"output_tokens":               5,
					"cache_read_input_tokens":     3,
					"cache_creation_input_tokens": 2,
				},
			},
		},
	})
	if usage == nil {
		t.Fatal("expected session usage")
	}
	if usage["totalTokens"] != 140 {
		t.Fatalf("totalTokens = %v, want 140", usage["totalTokens"])
	}
}

func TestComputeSessionUsageFromEnvelopesUsesMaxPerResponseID(t *testing.T) {
	envelopes := []wsx.Envelope{
		{
			Type: "item.completed",
			Data: map[string]any{
				"message": map[string]any{
					"type": "assistant",
					"message": map[string]any{
						"id":    "resp-1",
						"model": "claude",
						"usage": map[string]any{
							"input_tokens":  100,
							"output_tokens": 20,
						},
					},
				},
			},
		},
		{
			Type: "item.completed",
			Data: map[string]any{
				"message": map[string]any{
					"type": "assistant",
					"message": map[string]any{
						"id":    "resp-1",
						"model": "claude",
						"usage": map[string]any{
							"input_tokens":  0,
							"output_tokens": 0,
						},
					},
				},
			},
		},
	}
	usage := computeSessionUsageFromEnvelopes(envelopes)
	if usage == nil || usage["totalTokens"] != 120 {
		t.Fatalf("totalTokens = %v, want 120", usage["totalTokens"])
	}
}

func TestComputeSessionUsageFromMessagesSkipsSynthetic(t *testing.T) {
	if usage := computeSessionUsageFromMessages([]map[string]any{
		{
			"type": "assistant",
			"message": map[string]any{
				"model": "<synthetic>",
				"usage": map[string]any{"input_tokens": 100, "output_tokens": 20},
			},
		},
	}); usage != nil {
		t.Fatalf("expected nil usage, got %#v", usage)
	}
}
