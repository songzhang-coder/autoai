package kernel

import "testing"

func TestCompactPolicyTokens(t *testing.T) {
	t.Parallel()
	if CompactTriggerTokens(CompactBot) != BotCompactTokens {
		t.Fatalf("bot trigger=%d", CompactTriggerTokens(CompactBot))
	}
	if CompactTriggerTokens(CompactNormal) != 0 {
		t.Fatalf("normal trigger should be 0")
	}
	if CompactRawMaxTokens(CompactBot, 80_000) != BotCompactTokens {
		t.Fatalf("bot rawMax")
	}
	if CompactRawMaxTokens(CompactNormal, 80_000) != 80_000 {
		t.Fatalf("normal rawMax")
	}
	if CompactRawMaxTokens(CompactNormal, 0) != DefaultModelContextWindow {
		t.Fatalf("normal default rawMax=%d", CompactRawMaxTokens(CompactNormal, 0))
	}
	if CompactAutoCeiling(CompactBot, 200_000) != BotCompactTokens {
		t.Fatalf("bot auto ceiling under large model")
	}
	if CompactAutoCeiling(CompactBot, 80_000) != 80_000 {
		t.Fatalf("bot auto ceiling capped by model")
	}
	if CompactAutoCeiling(CompactNormal, 80_000) != 80_000 {
		t.Fatalf("normal auto ceiling")
	}
}

func TestRefreshContextUsageMax(t *testing.T) {
	t.Parallel()
	got := RefreshContextUsageMax(map[string]any{
		"totalTokens":  64_000,
		"rawMaxTokens": 128_000,
		"percentage":   50.0,
		"categories":   []any{map[string]any{"name": "Conversation", "tokens": 64_000}},
	}, CompactNormal, 0)
	row, ok := got.(map[string]any)
	if !ok {
		t.Fatalf("got=%T", got)
	}
	if row["rawMaxTokens"] != DefaultModelContextWindow {
		t.Fatalf("rawMax=%v", row["rawMaxTokens"])
	}
	if row["percentage"] != 6.4 {
		t.Fatalf("percentage=%v", row["percentage"])
	}
}
