package store

import (
	"testing"
)

func TestAggregateTimelineUnitsPairsAndListsFlat(t *testing.T) {
	t.Parallel()
	items := []map[string]any{
		{
			"runId":   "main",
			"index":   0,
			"cursor":  "c0",
			"summary": true,
			"ts":      "2026-11-24T01:00:00Z",
			"message": map[string]any{
				"type": "assistant",
				"message": map[string]any{
					"role": "assistant",
					"content": []any{
						map[string]any{
							"type":  "tool_use",
							"id":    "t1",
							"name":  "Bash",
							"title": "列目录",
							"input": map[string]any{"command": "ls", "reason": "列目录"},
						},
					},
				},
			},
		},
		{
			"runId":   "main",
			"index":   1,
			"cursor":  "c1",
			"summary": true,
			"ts":      "2026-11-24T01:00:01Z",
			"message": map[string]any{
				"type": "user",
				"message": map[string]any{
					"role": "user",
					"content": []any{
						map[string]any{
							"type":        "tool_result",
							"tool_use_id": "t1",
							"durationMs":  1200,
						},
					},
				},
			},
		},
		{
			"runId":   "main",
			"index":   2,
			"cursor":  "c2",
			"summary": true,
			"ts":      "2026-11-24T01:00:02Z",
			"message": map[string]any{
				"type": "assistant",
				"message": map[string]any{
					"role": "assistant",
					"content": []any{
						map[string]any{
							"type":  "tool_use",
							"id":    "t2",
							"name":  "Read",
							"title": "读文件",
						},
					},
				},
			},
		},
		{
			"runId":   "main",
			"index":   3,
			"cursor":  "c3",
			"summary": true,
			"ts":      "2026-11-24T01:00:03Z",
			"message": map[string]any{
				"type": "user",
				"message": map[string]any{
					"role": "user",
					"content": []any{
						map[string]any{
							"type":        "tool_result",
							"tool_use_id": "t2",
							"durationMs":  100,
						},
					},
				},
			},
		},
		{
			"runId": "main",
			"index": 4,
			"ts":    "2026-11-24T01:00:04Z",
			"message": map[string]any{
				"type": "assistant",
				"message": map[string]any{
					"role":    "assistant",
					"content": []any{map[string]any{"type": "text", "text": "好了"}},
				},
			},
		},
	}
	units := AggregateTimelineUnits(items, "sess-1")
	if len(units) != 3 {
		t.Fatalf("want tool + tool + message, got %d %#v", len(units), units)
	}
	t1 := units[0]
	if t1["kind"] != "tool" || t1["toolUseId"] != "t1" || t1["listTitle"] != "列目录" {
		t.Fatalf("t1=%v", t1)
	}
	if t1["statusLabel"] != "成功 · 1.2s" || t1["sessionId"] != "sess-1" || t1["historyCursor"] != "c0" {
		t.Fatalf("t1 meta=%v", t1)
	}
	t2 := units[1]
	if t2["kind"] != "tool" || t2["toolUseId"] != "t2" || t2["statusLabel"] != "成功 · 0.1s" {
		t.Fatalf("t2=%v", t2)
	}
	msg := units[2]
	if msg["kind"] != "message" || msg["text"] != "好了" {
		t.Fatalf("msg=%v", msg)
	}
}

func TestFormatToolDurationMs(t *testing.T) {
	t.Parallel()
	if got := formatToolDurationMs(1200); got != "1.2s" {
		t.Fatalf("1200=%q", got)
	}
	if got := formatToolDurationMs(65_000); got != "1:05" {
		t.Fatalf("65000=%q", got)
	}
}
