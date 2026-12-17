package store

import (
	"context"
	"testing"

	"autoai/agent/internal/testdb"
)

func TestSessionTitleNeedsRepair(t *testing.T) {
	cases := []struct {
		name  string
		title string
		want  bool
	}{
		{name: "empty", title: "", want: true},
		{name: "blank", title: "   ", want: true},
		{name: "clean title", title: "会话标题修复", want: false},
		{name: "thinking draft", title: "1. **分析请求：** ** **输", want: true},
		{name: "too long", title: "这是一个非常长的标题它已经超过了二十四个字的上限所以必须被丢掉", want: true},
		{name: "markdown bold", title: "**会话标题**", want: true},
		{name: "multiline", title: "第一行\n第二行", want: true},
		{name: "list marker", title: "- 先分析请求", want: true},
		{name: "placeholder echo", title: "<标题>」 这是标题", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SessionTitleNeedsRepair(tc.title); got != tc.want {
				t.Fatalf("SessionTitleNeedsRepair(%q)=%v want %v", tc.title, got, tc.want)
			}
		})
	}
}

func TestNormalizeTitleSource(t *testing.T) {
	cases := map[string]string{
		"user":     TitleSourceUser,
		"USER":     TitleSourceUser,
		"fallback": TitleSourceFallback,
		"ai":       TitleSourceAI,
		"":         TitleSourceAI,
		"junk":     TitleSourceAI,
	}
	for input, want := range cases {
		if got := NormalizeTitleSource(input); got != want {
			t.Fatalf("NormalizeTitleSource(%q)=%q want %q", input, got, want)
		}
	}
}

func TestEnsureSessionFirstPromptWritesOnce(t *testing.T) {
	ctx := context.Background()
	s := NewFromDB(testdb.OpenDB(t))
	const user = "title-user"
	const sid = "sess-first-prompt"
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if err := s.EnsureSessionFirstPrompt(ctx, user, sid, "  把左侧标题修好  "); err != nil {
		t.Fatalf("first write: %v", err)
	}
	var first string
	if err := s.queryRow(ctx, `SELECT first_prompt FROM sessions WHERE id = $1`, sid).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if first != "把左侧标题修好" {
		t.Fatalf("first_prompt=%q", first)
	}
	if err := s.EnsureSessionFirstPrompt(ctx, user, sid, "不该覆盖"); err != nil {
		t.Fatalf("second write: %v", err)
	}
	if err := s.queryRow(ctx, `SELECT first_prompt FROM sessions WHERE id = $1`, sid).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if first != "把左侧标题修好" {
		t.Fatalf("first_prompt overwritten: %q", first)
	}
}
