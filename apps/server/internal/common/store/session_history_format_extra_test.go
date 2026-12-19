package store

import (
	"strings"
	"testing"

	"autoai/agent/internal/common/wsx"
)

func TestSliceCompactedReplayRangeExtra(t *testing.T) {
	if start, end, more, err := sliceCompactedReplayRange(0, 10, "", ""); err != nil || start != 0 || end != 0 || more {
		t.Fatalf("empty total = (%d,%d,%v,%v)", start, end, more, err)
	}
	if _, _, _, err := sliceCompactedReplayRange(5, 0, "", ""); err == nil {
		t.Fatalf("zero limit should error")
	}
	start, end, more, err := sliceCompactedReplayRange(100, 10, "50", "")
	if err != nil || start != 40 || end != 50 || !more {
		t.Fatalf("before window = (%d,%d,%v,%v)", start, end, more, err)
	}
	start, end, more, err = sliceCompactedReplayRange(100, 10, "", "-1")
	if err != nil || start != 0 || end != 10 || !more {
		t.Fatalf("after window = (%d,%d,%v,%v)", start, end, more, err)
	}
	start, end, more, err = sliceCompactedReplayRange(100, 10, "", "95")
	if err != nil || start != 96 || end != 100 || more {
		t.Fatalf("after tail = (%d,%d,%v,%v)", start, end, more, err)
	}
	if _, _, _, err := sliceCompactedReplayRange(10, 5, "bad", ""); err == nil {
		t.Fatalf("invalid before should error")
	}
	if _, _, _, err := sliceCompactedReplayRange(10, 5, "", "bad"); err == nil {
		t.Fatalf("invalid after should error")
	}
	start, end, more, err = sliceCompactedReplayRange(3, 10, "", "")
	if err != nil || start != 0 || end != 3 || more {
		t.Fatalf("default short total = (%d,%d,%v,%v)", start, end, more, err)
	}
}

func TestNormalizeTitleSourceExtra(t *testing.T) {
	cases := map[string]string{
		" user ":    TitleSourceUser,
		"FALLBACK":  TitleSourceFallback,
		"ai":        TitleSourceAI,
		"":          TitleSourceAI,
		"something": TitleSourceAI,
	}
	for in, want := range cases {
		if got := NormalizeTitleSource(in); got != want {
			t.Errorf("NormalizeTitleSource(%q)=%q want %q", in, got, want)
		}
	}
}

func TestEnvelopeTitlePromptStatusHelpers(t *testing.T) {
	env := wsx.Envelope{
		Type: "item.completed",
		Data: map[string]any{
			"customTitle": " 我的会话 ",
			"itemKind":    "user",
			"message": map[string]any{
				"type": "user",
				"message": map[string]any{
					"content": []any{map[string]any{"type": "text", "text": " 第一条   提问 "}},
				},
			},
		},
	}
	if title, source := titleFromEnvelope(env); title != "我的会话" || source != TitleSourceUser {
		t.Fatalf("custom title = %q source=%q", title, source)
	}
	if got := firstPromptFromEnvelope(env); got != "第一条 提问" {
		t.Fatalf("first prompt = %q", got)
	}
	if got := firstPromptFromEnvelope(wsx.Envelope{Type: "item.completed", Data: map[string]any{"itemKind": "assistant"}}); got != "" {
		t.Fatalf("assistant first prompt should be empty, got %q", got)
	}
	if got := firstPromptFromEnvelope(wsx.Envelope{Type: "turn.progress"}); got != "" {
		t.Fatalf("other event first prompt should be empty, got %q", got)
	}

	aiEnv := wsx.Envelope{Type: "item.completed", Data: map[string]any{"aiTitle": "AI 标题"}}
	if title, source := titleFromEnvelope(aiEnv); title != "AI 标题" || source != TitleSourceAI {
		t.Fatalf("ai title = %q source=%q", title, source)
	}

	if got := errorFromEnvelope(wsx.Envelope{Type: "session.error", Data: map[string]any{"message": " boom "}}); got != "boom" {
		t.Fatalf("error text = %q", got)
	}
	if got := errorFromEnvelope(wsx.Envelope{Type: "item.completed"}); got != "" {
		t.Fatalf("non-error should be empty, got %q", got)
	}
	if got := statusFromEnvelope(wsx.Envelope{Type: "session.error"}); got != SessionStatusFailed {
		t.Fatalf("session.error status = %q", got)
	}
	if got := statusFromEnvelope(wsx.Envelope{Type: "turn.terminal", Data: map[string]any{"status": "failed"}}); got != SessionStatusFailed {
		t.Fatalf("failed terminal status = %q", got)
	}
	if got := statusFromEnvelope(wsx.Envelope{Type: "turn.terminal", Data: map[string]any{"status": "cancelled"}}); got != "" {
		t.Fatalf("cancelled terminal should stay running, got %q", got)
	}
	if got := statusFromEnvelope(wsx.Envelope{Type: "turn.terminal", Data: map[string]any{"status": "resolved"}}); got != SessionStatusIdle {
		t.Fatalf("resolved terminal status = %q", got)
	}
	if got := statusFromEnvelope(wsx.Envelope{Type: "item.completed"}); got != "" {
		t.Fatalf("other status should be empty, got %q", got)
	}
}

func TestMessageBodySummaryHelpers(t *testing.T) {
	message := map[string]any{"message": map[string]any{"content": []any{
		map[string]any{"type": "text", "text": " hello "},
		map[string]any{"type": "tool_result", "text": "ignored"},
		map[string]any{"type": "text", "text": "world"},
	}}}
	if got := messageBodyText(message); got != "hello world" {
		t.Fatalf("body text = %q", got)
	}
	if got := messageBodyText(map[string]any{"message": map[string]any{"content": " plain   text "}}); got != "plain text" {
		t.Fatalf("string content = %q", got)
	}
	if got := messageBodyText(map[string]any{}); got != "" {
		t.Fatalf("missing body = %q", got)
	}
	if got := normalizeSummaryText(" a\n b  c "); got != "a b c" {
		t.Fatalf("normalize = %q", got)
	}
	long := strings.Repeat("字", 20)
	if got := trimSummaryText(long, 5); got != strings.Repeat("字", 5) {
		t.Fatalf("trim = %q", got)
	}
	if got := stringValue("x"); got != "x" {
		t.Fatalf("stringValue = %q", got)
	}
	if got := stringValue(3); got != "" {
		t.Fatalf("stringValue non-string = %q", got)
	}
}
