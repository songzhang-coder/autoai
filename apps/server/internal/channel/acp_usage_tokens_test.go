package channel

import (
	"encoding/json"
	"testing"

	"autoai/agent/internal/kernel"
)

func TestACPUsageScalarParsing(t *testing.T) {
	cases := []struct {
		value any
		want  int
	}{
		{int(3), 3},
		{int64(4), 4},
		{float64(5.9), 5},
		{json.Number("6"), 6},
		{json.Number("bad"), 0},
		{"7", 0},
		{nil, 0},
	}
	for _, tc := range cases {
		if got := intFromUsageAny(tc.value); got != tc.want {
			t.Errorf("intFromUsageAny(%#v)=%d want %d", tc.value, got, tc.want)
		}
	}
}

func TestACPTokenEstimates(t *testing.T) {
	if got := estimateACPTokens(""); got != 0 {
		t.Fatalf("empty text tokens = %d", got)
	}
	if got := estimateACPTokens("abcd"); got != 1 {
		t.Fatalf("4 chars tokens = %d", got)
	}
	if got := estimateACPTokens("abcde"); got != 2 {
		t.Fatalf("5 chars tokens = %d", got)
	}
	// rune 口径：4 个汉字 = 1 token。
	if got := estimateACPTokens("汉字四个"); got != 1 {
		t.Fatalf("4 runes tokens = %d", got)
	}
	if got := estimateACPTokensAny(nil); got != 0 {
		t.Fatalf("nil tokens = %d", got)
	}
	if got := estimateACPTokensAny("abcd"); got != 1 {
		t.Fatalf("string tokens = %d", got)
	}
	if got := estimateACPTokensAny(map[string]any{"a": "b"}); got <= 0 {
		t.Fatalf("json tokens should be positive, got %d", got)
	}
	if got := estimateACPTokensAny(make(chan int)); got != 0 {
		t.Fatalf("unmarshalable value tokens = %d", got)
	}
}

func TestACPOutputLineCount(t *testing.T) {
	cases := map[string]int{
		"":           0,
		"  \n":       0,
		"one":        1,
		"one\ntwo":   2,
		"one\ntwo\n": 2,
		"\n\n":       0,
	}
	for text, want := range cases {
		if got := acpOutputLineCount(text); got != want {
			t.Errorf("acpOutputLineCount(%q)=%d want %d", text, got, want)
		}
	}
}

func TestACPUsageSnapshots(t *testing.T) {
	if got := snapshotACPSessionUsage(nil); got != nil {
		t.Fatalf("nil state snapshot = %#v", got)
	}
	if got := snapshotACPSessionUsage(&acpSessionUsageState{}); got != nil {
		t.Fatalf("empty state snapshot = %#v", got)
	}
	snap := snapshotACPSessionUsage(&acpSessionUsageState{inputTokens: 10, outputTokens: 5, activeDurationMs: 7, contextUsedTokens: 12})
	if snap["totalTokens"] != 15 || snap["inputTokens"] != 10 || snap["outputTokens"] != 5 || snap["contextUsedTokens"] != 12 {
		t.Fatalf("unexpected snapshot: %#v", snap)
	}

	if got := acpContextUsageFromState(nil); got != nil {
		t.Fatalf("nil context usage = %#v", got)
	}
	if got := acpContextUsageFromState(&acpSessionUsageState{contextUsedTokens: 0}); got != nil {
		t.Fatalf("zero used context usage = %#v", got)
	}
	usage := acpContextUsageFromState(&acpSessionUsageState{contextUsedTokens: kernel.BotCompactTokens / 2})
	if usage["totalTokens"] != kernel.BotCompactTokens/2 || usage["rawMaxTokens"] != kernel.BotCompactTokens {
		t.Fatalf("unexpected context usage: %#v", usage)
	}
	if pct, ok := usage["percentage"].(float64); !ok || pct != 50 {
		t.Fatalf("unexpected percentage: %#v", usage["percentage"])
	}
	categories, ok := usage["categories"].([]any)
	if !ok || len(categories) != 1 {
		t.Fatalf("unexpected categories: %#v", usage["categories"])
	}
	if bucket := categories[0].(map[string]any); bucket["name"] != "Conversation" || bucket["tokens"] != kernel.BotCompactTokens/2 {
		t.Fatalf("unexpected category bucket: %#v", bucket)
	}
	neg := acpConversationCategories(-3)
	if neg[0].(map[string]any)["tokens"] != 0 {
		t.Fatalf("negative tokens should clamp to 0: %#v", neg)
	}
}
