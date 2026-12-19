package bots

import (
	"testing"
	"time"

	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
)

func TestWakeFocusAndUrgentHelpers(t *testing.T) {
	if got := wakeFocusFromPrompt("  "); got != "" {
		t.Fatalf("blank prompt focus = %q", got)
	}
	if got := wakeFocusFromPrompt(standingWakeText); got != "" {
		t.Fatalf("standing prompt should have no focus, got %q", got)
	}
	if got := wakeFocusFromPrompt(standingWakeText + "\n本轮焦点：处理告警"); got != "处理告警" {
		t.Fatalf("focus extraction = %q", got)
	}
	if got := wakeFocusFromPrompt("普通消息"); got != "普通消息" {
		t.Fatalf("plain prompt focus = %q", got)
	}
	if hasUrgentWakeBlocks("") {
		t.Fatalf("empty wake blocks must not be urgent")
	}
	if hasUrgentWakeBlocks(store.EncodeWakeBlocks(map[string]string{store.WakeBlockAssistant: "main"})) {
		t.Fatalf("assistant-only blocks must not be urgent")
	}
	if !hasUrgentWakeBlocks(store.EncodeWakeBlocks(map[string]string{"task:1": "job"})) {
		t.Fatalf("task block should be urgent")
	}
	if !hasUrgentWakeBlocks(store.EncodeWakeBlocks(map[string]string{"session": "inbound"})) {
		t.Fatalf("session block should be urgent")
	}
}

func TestParseAlarmTimeHelpers(t *testing.T) {
	if _, ok := parseAlarmTime(""); ok {
		t.Fatalf("empty alarm must be invalid")
	}
	if _, ok := parseAlarmTime("nope"); ok {
		t.Fatalf("garbage alarm must be invalid")
	}
	if got, ok := parseAlarmTime("2026-01-02T03:04:05Z"); !ok || got.Location() != time.UTC || got.Hour() != 3 {
		t.Fatalf("rfc3339 alarm = %v ok=%v", got, ok)
	}
	if got, ok := parseAlarmTime("2026-01-02T03:04:05.5+08:00"); !ok || got.UTC().Hour() != 19 {
		t.Fatalf("offset alarm should convert to UTC: %v ok=%v", got, ok)
	}
}

func TestTaskReportWakeTextHelper(t *testing.T) {
	if got := taskReportWakeText(kernel.TaskReportStopped, " s-1 ", " 标题 "); got != "ViewSession s-1 stopped。标题" {
		t.Fatalf("stopped wake text = %q", got)
	}
	if got := taskReportWakeText(kernel.TaskReportMaxTurns, "s-2", ""); got != "ViewSession s-2 max_turns。" {
		t.Fatalf("max turns wake text = %q", got)
	}
	if got := taskReportWakeText(kernel.TaskReportFailed, "s-3", ""); got != "ViewSession s-3 failed。" {
		t.Fatalf("failed wake text = %q", got)
	}
	if got := taskReportWakeText("other", "s-4", ""); got != "ViewSession s-4。" {
		t.Fatalf("default wake text = %q", got)
	}
}

func TestPayloadScalarHelpers(t *testing.T) {
	if got := anyString("x"); got != "x" {
		t.Fatalf("anyString = %q", got)
	}
	if got := anyString(3); got != "" {
		t.Fatalf("anyString non-string = %q", got)
	}
	cases := []struct {
		v    any
		want float64
		ok   bool
	}{
		{float64(1.5), 1.5, true},
		{int(2), 2, true},
		{int64(3), 3, true},
		{" 4.5 ", 4.5, true},
		{" ", 0, false},
		{"bad", 0, false},
		{true, 0, false},
		{nil, 0, false},
	}
	for _, tc := range cases {
		got, ok := payloadNumber(tc.v)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("payloadNumber(%#v)=(%v,%v) want (%v,%v)", tc.v, got, ok, tc.want, tc.ok)
		}
	}
}

func TestParseSleepCronEdgeCases(t *testing.T) {
	// 缺省：无 until/seconds → 默认 6 小时后，text 可来自 prompt。
	until, text, cancel, err := parseSleep(map[string]any{"prompt": " 继续 "})
	if err != nil || cancel || text != "继续" || until == "" {
		t.Fatalf("default sleep = until=%q text=%q cancel=%v err=%v", until, text, cancel, err)
	}
	if parsed, ok := parseAlarmTime(until); !ok || parsed.Before(time.Now().UTC().Add(defaultWakeAfter-time.Minute)) {
		t.Fatalf("default until should be ~6h ahead: %q", until)
	}
	// seconds=0 → cancel。
	if _, _, cancel, err := parseSleep(map[string]any{"seconds": float64(0), "text": "stop"}); err != nil || !cancel {
		t.Fatalf("seconds=0 should cancel: cancel=%v err=%v", cancel, err)
	}
	// 非法 until 报错。
	if _, _, _, err := parseSleep(map[string]any{"until": "bad"}); err == nil {
		t.Fatalf("invalid until should error")
	}
	// clear=true 字符串/布尔。
	clear, _, err := parseCron(map[string]any{"clear": true})
	if err != nil || !clear {
		t.Fatalf("clear bool failed: clear=%v err=%v", clear, err)
	}
	clear, _, err = parseCron(map[string]any{"clear": "true"})
	if err != nil || !clear {
		t.Fatalf("clear string failed: clear=%v err=%v", clear, err)
	}
	// 空 expr = 删除该 id，不校验。
	clear, entry, err := parseCron(map[string]any{"id": " job ", "expr": "  "})
	if err != nil || clear || entry.ID != "job" || entry.Expr != "" {
		t.Fatalf("empty expr cron = clear=%v entry=%#v err=%v", clear, entry, err)
	}
	// 非法 expr 报错。
	if _, _, err := parseCron(map[string]any{"id": "job", "expr": "not a cron"}); err == nil {
		t.Fatalf("invalid cron expr should error")
	}
}
