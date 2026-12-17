package store

import (
	"encoding/json"
	"testing"
)

func TestProjectBotImFromReplyAndWake(t *testing.T) {
	sid := "sess-1"
	rows := []SessionEventRecord{
		eventRow("item.completed", map[string]any{
			"ts": "2026-11-20T08:54:24Z",
			"data": map[string]any{
				"beat":  "intro",
				"index": 0,
				"message": map[string]any{
					"type": "user",
					"message": map[string]any{
						"role":    "user",
						"content": []any{map[string]any{"type": "text", "text": "向用户介绍你自己，并按岗位职责开始工作。"}},
					},
				},
			},
		}, "2026-11-20T08:54:24Z"),
		eventRow("channel.reply", map[string]any{
			"ts": "2026-11-20T08:56:21Z",
			"data": map[string]any{
				"kind":   "form",
				"title":  "示例项目日常开局",
				"callId": "c1",
				"questions": []any{
					map[string]any{"header": "项目路径", "question": "确认路径"},
				},
			},
		}, "2026-11-20T08:56:21Z"),
		eventRow("channel.reply", map[string]any{
			"ts": "2026-11-20T08:59:32Z",
			"data": map[string]any{
				"kind": "text",
				"text": "摸底会话已完成",
			},
		}, "2026-11-20T08:59:32Z"),
		eventRow("item.completed", map[string]any{
			"ts": "2026-11-21T00:00:05Z",
			"data": map[string]any{
				"beat":  "wake",
				"index": 131,
				"message": map[string]any{
					"type": "user",
					"message": map[string]any{
						"role": "user",
						"content": []any{map[string]any{
							"type": "text",
							"text": "继续岗位职责\n本轮焦点：等表单",
						}},
					},
				},
			},
		}, "2026-11-21T00:00:05Z"),
		eventRow("item.completed", map[string]any{
			"ts": "2026-11-21T00:00:20Z",
			"data": map[string]any{
				"index":    132,
				"itemKind": "assistant",
				"message": map[string]any{
					"type": "assistant",
					"message": map[string]any{
						"role": "assistant",
						"content": []any{map[string]any{
							"type": "text",
							"text": "助手正文不应进 IM",
						}},
					},
				},
			},
		}, "2026-11-21T00:00:20Z"),
		eventRow("channel.reply", map[string]any{
			"ts": "2026-11-21T00:00:35Z",
			"data": map[string]any{
				"kind": "text",
				"text": "早间巡检无变化",
			},
		}, "2026-11-21T00:00:35Z"),
	}

	got := ProjectBotIm(sid, rows)
	if len(got) != 5 {
		t.Fatalf("messages=%d want 5: %+v", len(got), got)
	}
	if got[0].Role != "notice" || got[0].Meta["title"] != "开工" {
		t.Fatalf("intro=%+v", got[0])
	}
	if got[1].Type != "form" || got[1].Text != "示例项目日常开局" {
		t.Fatalf("form=%+v", got[1])
	}
	if got[2].Role != "assistant" || got[2].Text != "摸底会话已完成" {
		t.Fatalf("reply=%+v", got[2])
	}
	if got[3].Role != "notice" || got[3].Meta["title"] != "Wake" {
		t.Fatalf("wake=%+v", got[3])
	}
	if got[4].Text != "早间巡检无变化" {
		t.Fatalf("patrol=%+v", got[4])
	}
}

func TestProjectBotImFormAnswered(t *testing.T) {
	sid := "sess-form"
	rows := []SessionEventRecord{
		eventRow("channel.reply", map[string]any{
			"ts": "2026-11-20T08:56:21Z",
			"data": map[string]any{
				"kind":   "form",
				"title":  "部署",
				"callId": "open",
				"questions": []any{
					map[string]any{"question": "环境？"},
				},
			},
		}, "2026-11-20T08:56:21Z"),
		eventRow("channel.reply", map[string]any{
			"ts": "2026-11-20T08:57:21Z",
			"data": map[string]any{
				"kind":     "form",
				"title":    "部署",
				"callId":   "done",
				"answered": true,
				"questions": []any{
					map[string]any{"question": "环境？"},
				},
			},
		}, "2026-11-20T08:57:21Z"),
	}
	got := ProjectBotIm(sid, rows)
	if len(got) != 2 {
		t.Fatalf("messages=%d %+v", len(got), got)
	}
	if _, ok := got[0].Meta["answered"]; ok {
		t.Fatalf("open form stays unanswered: %+v", got[0].Meta)
	}
	if got[1].Meta["answered"] != true {
		t.Fatalf("answered=%v", got[1].Meta["answered"])
	}
	if got[1].ID != "reply-form:"+sid+":done" {
		t.Fatalf("id=%s", got[1].ID)
	}
}

func TestProjectBotImForSyncIncludesLegacyAssistant(t *testing.T) {
	sid := "sess-legacy"
	rows := []SessionEventRecord{
		eventRow("item.completed", map[string]any{
			"ts": "2026-10-23T08:47:07Z",
			"data": map[string]any{
				"index":    3,
				"itemKind": "assistant",
				"message": map[string]any{
					"type": "assistant",
					"message": map[string]any{
						"role": "assistant",
						"content": []any{map[string]any{
							"type": "text",
							"text": "先读技能再开干",
						}},
					},
				},
			},
		}, "2026-10-23T08:47:07Z"),
		eventRow("item.completed", map[string]any{
			"ts": "2026-10-23T09:00:00Z",
			"data": map[string]any{
				"index":    4,
				"itemKind": "user",
				"message": map[string]any{
					"type": "user",
					"message": map[string]any{
						"role":    "user",
						"content": []any{map[string]any{"type": "text", "text": "继续"}},
					},
				},
			},
		}, "2026-10-23T09:00:00Z"),
		eventRow("channel.reply", map[string]any{
			"ts": "2026-11-20T06:03:37Z",
			"data": map[string]any{
				"kind": "text",
				"text": "改走 Reply 了",
			},
		}, "2026-11-20T06:03:37Z"),
		eventRow("item.completed", map[string]any{
			"ts": "2026-11-20T06:04:00Z",
			"data": map[string]any{
				"index":    200,
				"itemKind": "assistant",
				"message": map[string]any{
					"type": "assistant",
					"message": map[string]any{
						"role": "assistant",
						"content": []any{map[string]any{
							"type": "text",
							"text": "Reply 之后的内心独白不应进 IM",
						}},
					},
				},
			},
		}, "2026-11-20T06:04:00Z"),
	}

	live := ProjectBotIm(sid, rows)
	if len(live) != 2 {
		t.Fatalf("live messages=%d want 2: %+v", len(live), live)
	}
	if live[0].Role != "user" || live[1].Text != "改走 Reply 了" {
		t.Fatalf("live=%+v", live)
	}

	synced := ProjectBotImForSync(sid, rows)
	if len(synced) != 3 {
		t.Fatalf("sync messages=%d want 3: %+v", len(synced), synced)
	}
	if synced[0].Role != "assistant" || synced[0].Text != "先读技能再开干" {
		t.Fatalf("legacy assistant=%+v", synced[0])
	}
	if synced[1].Role != "user" || synced[1].Text != "继续" {
		t.Fatalf("user=%+v", synced[1])
	}
	if synced[2].Text != "改走 Reply 了" {
		t.Fatalf("reply=%+v", synced[2])
	}
}

func TestProjectBotImSameMediaPathTwice(t *testing.T) {
	sid := "sess-media"
	path := "/home/autoai/deck.pdf"
	rows := []SessionEventRecord{
		eventRow("channel.reply", map[string]any{
			"ts": "2026-11-23T03:44:01Z",
			"data": map[string]any{
				"kind":    "file",
				"path":    path,
				"absPath": path,
				"name":    "deck.pdf",
				"title":   "deck.pdf",
			},
		}, "2026-11-23T03:44:01Z"),
		eventRow("channel.reply", map[string]any{
			"ts": "2026-11-23T03:47:13Z",
			"data": map[string]any{
				"kind":    "file",
				"path":    path,
				"absPath": path,
				"name":    "deck.pdf",
				"title":   "deck.pdf",
			},
		}, "2026-11-23T03:47:13Z"),
	}
	got := ProjectBotIm(sid, rows)
	if len(got) != 2 {
		t.Fatalf("messages=%d want 2 (same path must both show): %+v", len(got), got)
	}
	if got[0].ID == got[1].ID {
		t.Fatalf("ids must differ: %q", got[0].ID)
	}
}

func TestProjectBotImSkipsToolResultWithWakeBeat(t *testing.T) {
	sid := "sess-tool-wake"
	rows := []SessionEventRecord{
		eventRow("item.completed", map[string]any{
			"ts": "2026-12-11T09:22:32Z",
			"data": map[string]any{
				"beat":     "wake",
				"index":    293,
				"itemKind": "tool_result",
				"message": map[string]any{
					"type": "user",
					"message": map[string]any{
						"role": "user",
						"content": []any{map[string]any{
							"type": "tool_result", "content": "skill base dir",
						}},
					},
				},
			},
		}, "2026-12-11T09:22:32Z"),
		eventRow("item.completed", map[string]any{
			"ts": "2026-12-11T09:21:28Z",
			"data": map[string]any{
				"beat":     "wake",
				"index":    100,
				"itemKind": "user",
				"message": map[string]any{
					"type": "user",
					"message": map[string]any{
						"role": "user",
						"content": []any{map[string]any{
							"type": "text",
							"text": "继续岗位职责\n本轮焦点：巡检",
						}},
					},
				},
			},
		}, "2026-12-11T09:21:28Z"),
	}
	got := ProjectBotIm(sid, rows)
	if len(got) != 1 {
		t.Fatalf("messages=%d want 1 real wake: %+v", len(got), got)
	}
	if got[0].Type != "notice" || got[0].Text == "" {
		t.Fatalf("want wake notice with text: %+v", got[0])
	}
}

func eventRow(typ string, payload map[string]any, created string) SessionEventRecord {
	raw, _ := json.Marshal(payload)
	return SessionEventRecord{
		EventType:   typ,
		PayloadJSON: string(raw),
		CreatedAt:   created,
	}
}
