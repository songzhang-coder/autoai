package store

import (
	"testing"
	"time"
)

func TestWakeHelperParsing(t *testing.T) {
	if got := ParseWakeBlocks(""); len(got) != 0 {
		t.Fatalf("empty should yield empty map, got %#v", got)
	}
	if got := ParseWakeBlocks("  旧纯文本  "); got[WakeBlockAssistant] != "旧纯文本" || len(got) != 1 {
		t.Fatalf("legacy plain text should map to assistant, got %#v", got)
	}
	jsonRaw := `{"assistant":" 早报 ","task:t1":"巡检","":"x","empty":"  "}`
	got := ParseWakeBlocks(jsonRaw)
	if got[WakeBlockAssistant] != "早报" || got["task:t1"] != "巡检" || len(got) != 2 {
		t.Fatalf("unexpected parsed blocks: %#v", got)
	}
	// 以 { 开头但不是合法 JSON 时，按旧纯文本兜底。
	if got := ParseWakeBlocks("{not-json"); got[WakeBlockAssistant] != "{not-json" {
		t.Fatalf("invalid json should fall back to plain text, got %#v", got)
	}
}

func TestEncodeAndRenderWakeBlocks(t *testing.T) {
	if got := EncodeWakeBlocks(nil); got != "" {
		t.Fatalf("nil map should encode empty, got %q", got)
	}
	if got := EncodeWakeBlocks(map[string]string{" ": "x", "k": "  "}); got != "" {
		t.Fatalf("blank entries should encode empty, got %q", got)
	}
	encoded := EncodeWakeBlocks(map[string]string{"task:b": " B ", WakeBlockAssistant: "A", "task:a": "A2"})
	parsed := ParseWakeBlocks(encoded)
	if parsed[WakeBlockAssistant] != "A" || parsed["task:a"] != "A2" || parsed["task:b"] != "B" {
		t.Fatalf("roundtrip mismatch: %#v", parsed)
	}
	if got := RenderWakeBlocks(nil); got != "" {
		t.Fatalf("render nil should be empty, got %q", got)
	}
	// assistant 优先，其余按 key 排序。
	rendered := RenderWakeBlocks(map[string]string{"task:z": "z", WakeBlockAssistant: "main", "task:a": "a"})
	if rendered != "main\na\nz" {
		t.Fatalf("unexpected render order: %q", rendered)
	}
	if got := BotWakeFocus(EncodeWakeBlocks(map[string]string{WakeBlockAssistant: "focus"})); got != "focus" {
		t.Fatalf("unexpected focus: %q", got)
	}
}

func TestDueWakeParts(t *testing.T) {
	raw := EncodeWakeBlocks(map[string]string{WakeBlockAssistant: "main", "task:a": "job"})
	due, kept := DueWakeParts(raw, false)
	if due["task:a"] != "job" || len(due) != 1 {
		t.Fatalf("non-work time should only expire plugin blocks, due=%#v", due)
	}
	if kept[WakeBlockAssistant] != "main" || len(kept) != 1 {
		t.Fatalf("assistant block should be kept, kept=%#v", kept)
	}
	due, kept = DueWakeParts(raw, true)
	if len(kept) != 0 || due[WakeBlockAssistant] != "main" || due["task:a"] != "job" {
		t.Fatalf("work due should expire all blocks, due=%#v kept=%#v", due, kept)
	}
}

func TestMergeWakeFocus(t *testing.T) {
	if got := MergeWakeFocus("a\n b \n", " b\nc\na\n\nd"); got != "a\nb\nc\nd" {
		t.Fatalf("unexpected merged focus: %q", got)
	}
	if got := MergeWakeFocus("", " "); got != "" {
		t.Fatalf("blank merge should be empty, got %q", got)
	}
}

func TestEarlierRFC3339AndWakeAtDue(t *testing.T) {
	if got := earlierRFC3339("", "2026-01-02T03:04:05Z"); got != "2026-01-02T03:04:05Z" {
		t.Fatalf("empty a should return b, got %q", got)
	}
	if got := earlierRFC3339("2026-01-02T03:04:05Z", ""); got != "2026-01-02T03:04:05Z" {
		t.Fatalf("empty b should return a, got %q", got)
	}
	early, late := "2026-01-02T03:04:05Z", "2026-01-02T04:04:05Z"
	if got := earlierRFC3339(late, early); got != early {
		t.Fatalf("expected earlier value, got %q", got)
	}
	if got := earlierRFC3339(early, late); got != early {
		t.Fatalf("expected earlier value, got %q", got)
	}
	if got := earlierRFC3339("bad", late); got != late {
		t.Fatalf("invalid first should return second, got %q", got)
	}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if WakeAtDue("", now) || WakeAtDue("bad", now) {
		t.Fatalf("empty/invalid wakeAt must not be due")
	}
	if !WakeAtDue("2026-01-02T03:04:04.5Z", now) {
		t.Fatalf("past wakeAt should be due")
	}
	if WakeAtDue("2026-01-02T03:04:06Z", now) {
		t.Fatalf("future wakeAt must not be due")
	}
}
