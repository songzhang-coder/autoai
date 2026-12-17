package store

import (
	"strings"
	"testing"
	"time"
)

func TestWakeCronEncodeParseUpsert(t *testing.T) {
	raw := EncodeWakeCron([]WakeCronEntry{
		{ID: "standup", Expr: "0 9 * * 1-5", TZ: "Asia/Shanghai", Text: "早报"},
	})
	got := ParseWakeCron(raw)
	if len(got) != 1 || got[0].ID != "standup" || got[0].Expr != "0 9 * * 1-5" || got[0].Text != "早报" {
		t.Fatalf("parse=%+v raw=%q", got, raw)
	}
	raw = UpsertWakeCron(raw, WakeCronEntry{ID: "standup", Expr: "0 10 * * *", Text: "晚一点"})
	got = ParseWakeCron(raw)
	if len(got) != 1 || got[0].Expr != "0 10 * * *" || got[0].Text != "晚一点" {
		t.Fatalf("upsert=%+v", got)
	}
	raw = UpsertWakeCron(raw, WakeCronEntry{ID: "standup", Expr: ""})
	if ParseWakeCron(raw) != nil && len(ParseWakeCron(raw)) != 0 {
		t.Fatalf("delete=%q", raw)
	}
}

func TestValidateWakeCronEntry(t *testing.T) {
	if err := ValidateWakeCronEntry(WakeCronEntry{Expr: "0 9 * * 1-5"}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateWakeCronEntry(WakeCronEntry{Expr: "not-cron"}); err == nil {
		t.Fatal("expected bad expr")
	}
	if err := ValidateWakeCronEntry(WakeCronEntry{Expr: "0 9 * * 1-5", TZ: "Not/AZone"}); err == nil {
		t.Fatal("expected bad tz")
	}
}

func TestNextCronWakeAtAndDueFocus(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	// 2026-03-09 是周一；08:59 上海 → 下次 09:00。
	now := time.Date(2026, 3, 9, 8, 59, 0, 0, loc)
	raw := EncodeWakeCron([]WakeCronEntry{
		{ID: "standup", Expr: "0 9 * * 1-5", TZ: "Asia/Shanghai", Text: "工作日早报"},
	})
	next := NextCronWakeAt(raw, now)
	got, err := time.Parse(time.RFC3339Nano, next)
	if err != nil {
		t.Fatalf("next=%q err=%v", next, err)
	}
	want := time.Date(2026, 3, 9, 9, 0, 0, 0, loc).UTC()
	if !got.Equal(want) {
		t.Fatalf("next=%v want=%v", got, want)
	}
	if DueCronFocus(raw, now) != "" {
		t.Fatalf("not due yet")
	}
	dueAt := time.Date(2026, 3, 9, 9, 0, 30, 0, loc)
	if focus := DueCronFocus(raw, dueAt); focus != "工作日早报" {
		t.Fatalf("due focus=%q", focus)
	}
	folded := FoldCronWakeAt(now.Add(2*time.Hour).UTC().Format(time.RFC3339Nano), raw, now)
	if !strings.HasPrefix(folded, "2026-03-09T01:00:00") { // 09:00 CST = 01:00 UTC
		t.Fatalf("fold earlier cron=%q", folded)
	}
}
