package store

import (
	"strconv"
	"testing"
)

func TestProjectBotRailEmitsBubbles(t *testing.T) {
	userMsg := func(text string) map[string]any {
		return map[string]any{
			"type": "user",
			"message": map[string]any{
				"role":    "user",
				"content": []any{map[string]any{"type": "text", "text": text}},
			},
		}
	}
	assistantMsg := func(text string, tools int) map[string]any {
		content := make([]any, 0, tools+1)
		for i := 0; i < tools; i++ {
			content = append(content, map[string]any{
				"type": "tool_use", "id": "t" + strconv.Itoa(i), "name": "Bash", "input": map[string]any{},
			})
		}
		if text != "" {
			content = append(content, map[string]any{"type": "text", "text": text})
		}
		return map[string]any{
			"type": "assistant",
			"message": map[string]any{
				"role":    "assistant",
				"content": content,
			},
		}
	}
	toolOnlyUser := map[string]any{
		"type": "user",
		"message": map[string]any{
			"role": "user",
			"content": []any{map[string]any{
				"type": "tool_result", "tool_use_id": "t0", "content": "ok",
			}},
		},
	}

	messages := []map[string]any{
		{"cursor": "c1", "ts": "2026-11-01T08:00:00Z", "scheduledTrigger": true, "beat": "intro", "message": userMsg("介绍自己")},
		{"cursor": "c2", "ts": "2026-11-01T08:01:00Z", "message": assistantMsg("开工完成", 2)},
		{"cursor": "c3", "ts": "2026-11-01T08:01:30Z", "message": toolOnlyUser},
		{"cursor": "c4", "ts": "2026-11-01T09:00:00Z", "scheduledTrigger": true, "beat": "wake", "message": userMsg("继续岗位职责\n本轮焦点：示例甲：IM你好")},
		{"cursor": "c5", "ts": "2026-11-01T09:05:00Z", "message": assistantMsg("巡检结束", 1)},
		{"cursor": "c6", "ts": "2026-11-01T10:00:00Z", "message": userMsg("改一下标题")},
		{"cursor": "c7", "ts": "2026-11-01T10:01:00Z", "message": assistantMsg("已改", 0)},
		{"cursor": "c8", "ts": "2026-11-01T11:00:00Z", "scheduledTrigger": true, "beat": "wake", "message": userMsg("继续岗位职责")},
	}

	got := ProjectBotRail(messages)
	if len(got) != 7 {
		t.Fatalf("entries=%d want 7: %+v", len(got), got)
	}
	if got[0].Kind != "notice" || got[0].Title != "开工" || got[0].Lead != "" || got[0].From != "c1" || got[0].Before != "c2" {
		t.Fatalf("intro notice=%+v", got[0])
	}
	if got[1].Kind != "bot" || got[1].Lead != "开工完成" || got[1].ToolCount != 2 || got[1].From != "c2" || got[1].Before != "c4" {
		t.Fatalf("intro bot=%+v", got[1])
	}
	if got[2].Kind != "notice" || got[2].Title != "Wake" || got[2].Lead != "示例甲：IM你好" || got[2].From != "c4" || got[2].Before != "c5" {
		t.Fatalf("wake notice=%+v", got[2])
	}
	if got[3].Kind != "bot" || got[3].Lead != "巡检结束" || got[3].ToolCount != 1 || got[3].From != "c5" || got[3].Before != "c6" {
		t.Fatalf("wake bot=%+v", got[3])
	}
	if got[4].Kind != "user" || got[4].Title != "你" || got[4].Lead != "改一下标题" || got[4].Outcome != "" || got[4].Before != "c7" {
		t.Fatalf("user=%+v", got[4])
	}
	if got[5].Kind != "bot" || got[5].Lead != "已改" || got[5].Before != "c8" {
		t.Fatalf("reply bot=%+v", got[5])
	}
	if got[6].Kind != "notice" || got[6].Title != "Wake" || got[6].Lead != "继续岗位职责" || got[6].From != "c8" || got[6].Before != "" {
		t.Fatalf("standing wake=%+v", got[6])
	}
}

func TestProjectBotRailWakePromptWithoutBeatIsNotice(t *testing.T) {
	userMsg := func(text string) map[string]any {
		return map[string]any{
			"type": "user",
			"message": map[string]any{
				"role":    "user",
				"content": []any{map[string]any{"type": "text", "text": text}},
			},
		}
	}
	got := ProjectBotRail([]map[string]any{
		{"cursor": "c1", "ts": "2026-11-01T09:00:00Z", "message": userMsg("继续岗位职责\n本轮焦点：示例甲：IM你好")},
		{"cursor": "c2", "ts": "2026-11-01T10:00:00Z", "message": userMsg("继续岗位职责")},
	})
	if len(got) != 2 {
		t.Fatalf("entries=%d want 2: %+v", len(got), got)
	}
	if got[0].Kind != "notice" || got[0].Title != "Wake" || got[0].Lead != "示例甲：IM你好" {
		t.Fatalf("focus wake=%+v", got[0])
	}
	if got[1].Kind != "notice" || got[1].Title != "Wake" || got[1].Lead != "继续岗位职责" {
		t.Fatalf("standing wake=%+v", got[1])
	}
}

func TestProjectBotRailOneBubblePerAssistantBody(t *testing.T) {
	userMsg := func(text string) map[string]any {
		return map[string]any{
			"type": "user",
			"message": map[string]any{
				"role":    "user",
				"content": []any{map[string]any{"type": "text", "text": text}},
			},
		}
	}
	assistantMsg := func(text string, tools int) map[string]any {
		content := make([]any, 0, tools+1)
		for i := 0; i < tools; i++ {
			content = append(content, map[string]any{
				"type": "tool_use", "id": "t" + strconv.Itoa(i), "name": "Bash", "input": map[string]any{},
			})
		}
		if text != "" {
			content = append(content, map[string]any{"type": "text", "text": text})
		}
		return map[string]any{
			"type": "assistant",
			"message": map[string]any{
				"role":    "assistant",
				"content": content,
			},
		}
	}
	got := ProjectBotRail([]map[string]any{
		{"cursor": "c1", "ts": "2026-11-01T09:00:00Z", "scheduledTrigger": true, "beat": "wake", "message": userMsg("继续岗位职责\n本轮焦点：巡检")},
		{"cursor": "c2", "ts": "2026-11-01T09:01:00Z", "message": assistantMsg("先看群里。", 0)},
		{"cursor": "c3", "ts": "2026-11-01T09:02:00Z", "message": assistantMsg("张长星还没回。", 1)},
		{"cursor": "c4", "ts": "2026-11-01T09:03:00Z", "message": assistantMsg("十分钟后再扫。", 0)},
	})
	if len(got) != 4 {
		t.Fatalf("entries=%d want 4: %+v", len(got), got)
	}
	if got[0].Kind != "notice" || got[0].Title != "Wake" || got[0].Lead != "巡检" {
		t.Fatalf("wake=%+v", got[0])
	}
	if got[1].Kind != "bot" || got[1].Lead != "先看群里。" || got[1].ToolCount != 0 || got[1].From != "c2" {
		t.Fatalf("body1=%+v", got[1])
	}
	if got[2].Kind != "bot" || got[2].Lead != "张长星还没回。" || got[2].ToolCount != 1 || got[2].From != "c3" {
		t.Fatalf("body2=%+v", got[2])
	}
	if got[3].Kind != "bot" || got[3].Lead != "十分钟后再扫。" || got[3].From != "c4" {
		t.Fatalf("body3=%+v", got[3])
	}
}

func TestProjectBotRailPageHeadOrphanIsBotNotWork(t *testing.T) {
	assistantMsg := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"role": "assistant",
			"content": []any{
				map[string]any{"type": "tool_use", "id": "t0", "name": "Bash", "input": map[string]any{}},
				map[string]any{"type": "text", "text": "残段结论"},
			},
		},
	}
	got := ProjectBotRail([]map[string]any{
		{"cursor": "c9", "ts": "2026-11-01T11:00:00Z", "message": assistantMsg},
	})
	if len(got) != 1 {
		t.Fatalf("entries=%d want 1: %+v", len(got), got)
	}
	if got[0].Kind != "bot" || got[0].Title == "工作" || got[0].Lead != "残段结论" || got[0].ToolCount != 1 {
		t.Fatalf("orphan=%+v", got[0])
	}
}
