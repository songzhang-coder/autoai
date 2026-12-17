package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/common/wsx"
)

// deltaRecord 组一条 conversation.delta 落库记录；message 只带一段文本，便于断言顺序。
func deltaRecord(t *testing.T, seq int, runID, action string, index int, text string) SessionEventRecord {
	t.Helper()
	data := map[string]any{"action": action, "index": index, "messageStage": "normal"}
	if action != "message_removed" {
		data["message"] = map[string]any{
			"type":    "assistant",
			"message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": text}}},
		}
	}
	env := wsx.Envelope{
		ProtocolVersion: 3,
		EventID:         fmt.Sprintf("e%d", seq),
		SessionID:       "s1",
		TurnID:          "t1",
		RunID:           runID,
		Seq:             seq,
		Timestamp:       time.Date(2026, 1, 1, 0, 0, seq, 0, time.UTC),
		AgentName:       "u1",
		Kind:            "delta",
		Type:            "conversation.delta",
		Data:            data,
	}
	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	return SessionEventRecord{ID: env.EventID, SessionID: "s1", EventType: env.Type, PayloadJSON: string(raw)}
}

func otherRecord(t *testing.T, seq int, typ string) SessionEventRecord {
	t.Helper()
	raw, err := json.Marshal(wsx.Envelope{ProtocolVersion: 3, EventID: fmt.Sprintf("o%d", seq), SessionID: "s1", RunID: "main", Type: typ, Kind: "terminal", Data: map[string]any{"status": "resolved"}})
	if err != nil {
		t.Fatal(err)
	}
	return SessionEventRecord{ID: fmt.Sprintf("o%d", seq), SessionID: "s1", EventType: typ, PayloadJSON: string(raw)}
}

func messageTexts(t *testing.T, messages []map[string]any) []string {
	t.Helper()
	out := make([]string, 0, len(messages))
	for _, m := range messages {
		body, _ := m["message"].(map[string]any)
		content, _ := body["content"].([]any)
		block, _ := content[0].(map[string]any)
		out = append(out, block["text"].(string))
	}
	return out
}

func assertTexts(t *testing.T, got []string, want ...string) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("texts=%v want %v", got, want)
	}
}

// TestRebuildSessionMessagesFoldsDeltas 冷启动上下文：added 追加、updated 就地替换、其他事件类型忽略。
func TestRebuildSessionMessagesFoldsDeltas(t *testing.T) {
	records := []SessionEventRecord{
		deltaRecord(t, 1, "main", "message_added", 0, "q"),
		deltaRecord(t, 2, "main", "message_added", 1, "a-partial"),
		deltaRecord(t, 3, "main", "message_updated", 1, "a-final"),
		otherRecord(t, 4, "turn.terminal"),
		otherRecord(t, 5, "context.checkpoint"),
		deltaRecord(t, 6, "main", "message_added", 2, "q2"),
	}
	got, err := RebuildSessionMessages(records)
	if err != nil {
		t.Fatal(err)
	}
	assertTexts(t, messageTexts(t, got), "q", "a-final", "q2")
}

// TestRebuildSessionMessagesInsertAndRemove added 落在已有下标时插入，remove 删除并前移，越界 remove 忽略。
func TestRebuildSessionMessagesInsertAndRemove(t *testing.T) {
	records := []SessionEventRecord{
		deltaRecord(t, 1, "main", "message_added", 0, "a"),
		deltaRecord(t, 2, "main", "message_added", 1, "c"),
		deltaRecord(t, 3, "main", "message_added", 1, "b"),
		deltaRecord(t, 4, "main", "message_removed", 0, ""),
		deltaRecord(t, 5, "main", "message_removed", 9, ""),
	}
	got, err := RebuildSessionMessages(records)
	if err != nil {
		t.Fatal(err)
	}
	assertTexts(t, messageTexts(t, got), "b", "c")
}

// TestRebuildSessionMessagesPadsGaps 下标缺口补空槽；冷启动消息只含非空槽。
func TestRebuildSessionMessagesPadsGaps(t *testing.T) {
	records := []SessionEventRecord{
		deltaRecord(t, 1, "main", "message_added", 0, "a"),
		deltaRecord(t, 2, "main", "message_added", 3, "d"),
		deltaRecord(t, 3, "main", "message_updated", 5, "f"),
	}
	byRun, err := rebuildCompactedReplaySlotsByRun(records)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(byRun["main"]); n != 6 {
		t.Fatalf("slots=%d want 6 (gaps padded)", n)
	}
	got, err := RebuildSessionMessages(records)
	if err != nil {
		t.Fatal(err)
	}
	assertTexts(t, messageTexts(t, got), "a", "d", "f")
}

// TestRebuildSessionMessagesOnlyMain 非 main run 各自计数且不进冷启动上下文。
func TestRebuildSessionMessagesOnlyMain(t *testing.T) {
	records := []SessionEventRecord{
		deltaRecord(t, 1, "main", "message_added", 0, "main-0"),
		deltaRecord(t, 2, "other", "message_added", 0, "other-0"),
		deltaRecord(t, 3, "", "message_added", 1, "main-1"),
	}
	got, err := RebuildSessionMessages(records)
	if err != nil {
		t.Fatal(err)
	}
	assertTexts(t, messageTexts(t, got), "main-0", "main-1")
}

func checkpointRecord(t *testing.T, seq, fromIndex int, texts ...string) SessionEventRecord {
	t.Helper()
	messages := make([]any, 0, len(texts))
	for _, text := range texts {
		messages = append(messages, map[string]any{
			"type":    "user",
			"message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": text}}},
		})
	}
	raw, err := json.Marshal(wsx.Envelope{ProtocolVersion: 3, EventID: fmt.Sprintf("c%d", seq), SessionID: "s1", RunID: "main", Type: ContextCheckpointEvent, Kind: "snapshot", Data: map[string]any{"fromIndex": fromIndex, "messages": messages}})
	if err != nil {
		t.Fatal(err)
	}
	return SessionEventRecord{ID: fmt.Sprintf("c%d", seq), SessionID: "s1", EventType: ContextCheckpointEvent, PayloadJSON: string(raw)}
}

// TestRebuildRuntimeContextUsesLastCheckpoint 冷启动上下文取最后一个检查点 + 其后的 main 记录；展示历史仍是全部记录。
func TestRebuildRuntimeContextUsesLastCheckpoint(t *testing.T) {
	records := []SessionEventRecord{
		deltaRecord(t, 1, "main", "message_added", 0, "q1"),
		deltaRecord(t, 2, "main", "message_added", 1, "a1"),
		checkpointRecord(t, 3, 2, "summary-1"),
		deltaRecord(t, 4, "main", "message_added", 2, "q2"),
		checkpointRecord(t, 5, 3),
		deltaRecord(t, 6, "main", "message_added", 3, "q3"),
		deltaRecord(t, 7, "main", "message_added", 4, "a3"),
	}
	rc, err := RebuildRuntimeContext(records)
	if err != nil {
		t.Fatal(err)
	}
	assertTexts(t, messageTexts(t, rc.Messages), "q3", "a3")
	if rc.NextIndex != 5 {
		t.Fatalf("NextIndex=%d", rc.NextIndex)
	}

	// 仅有检查点、其后尚无 delta：NextIndex 仍取 fromIndex，避免协议切换从 0 撞旧槽。
	cpOnly, err := RebuildRuntimeContext(records[4:5])
	if err != nil {
		t.Fatal(err)
	}
	if cpOnly.NextIndex != 3 {
		t.Fatalf("checkpoint-only NextIndex=%d want 3", cpOnly.NextIndex)
	}

	full, err := RebuildSessionMessages(records)
	if err != nil {
		t.Fatal(err)
	}
	assertTexts(t, messageTexts(t, full), "q1", "a1", "q2", "q3", "a3")

	rc, err = RebuildRuntimeContext(records[:4])
	if err != nil {
		t.Fatal(err)
	}
	assertTexts(t, messageTexts(t, rc.Messages), "summary-1", "q2")

	rc, err = RebuildRuntimeContext(nil)
	if err != nil || len(rc.Messages) != 0 || rc.NextIndex != 0 {
		t.Fatalf("empty: %+v %v", rc, err)
	}

	// 只喂最后检查点 + 其后事件，与全量重建结果一致（冷启动读库路径）。
	tail := records[4:]
	got, err := RebuildRuntimeContext(tail)
	if err != nil {
		t.Fatal(err)
	}
	want, err := RebuildRuntimeContext(records)
	if err != nil {
		t.Fatal(err)
	}
	assertTexts(t, messageTexts(t, got.Messages), messageTexts(t, want.Messages)...)
	if got.NextIndex != want.NextIndex {
		t.Fatalf("NextIndex=%d want %d", got.NextIndex, want.NextIndex)
	}
}

// TestSlimHistoryMessagesForWireKeepsToolTitleInput 回放列表工具保留标题短入参，结果/截图去掉。
func TestSlimHistoryMessagesForWireKeepsToolTitleInput(t *testing.T) {
	huge := strings.Repeat("A", 80_000)
	items := []map[string]any{
		{
			"runId":        "main",
			"index":        0,
			"contextUsage": map[string]any{"totalTokens": 9},
			"message": map[string]any{
				"type": "assistant",
				"message": map[string]any{
					"role": "assistant",
					"content": []any{
						map[string]any{
							"type":      "tool_use",
							"id":        "t1",
							"name":      "Read",
							"startedAt": "2026-11-24T06:00:00.000000001Z",
							"input": map[string]any{
								"path":    "/tmp/x",
								"content": huge,
							},
						},
						map[string]any{
							"type": "tool_use",
							"id":   "t2",
							"name": "Bash",
							"input": map[string]any{
								"command": strings.Repeat("echo hi ", 40),
							},
						},
					},
				},
			},
		},
		{
			"runId": "main",
			"index": 1,
			"message": map[string]any{
				"type": "user",
				"message": map[string]any{
					"role": "user",
					"content": []any{
						map[string]any{
							"type":        "tool_result",
							"tool_use_id": "t1",
							"durationMs":  1234,
							"content":     huge,
							"images": []any{
								map[string]any{"mime": "image/png", "base64": huge},
							},
						},
					},
				},
			},
		},
	}
	SlimHistoryMessagesForWire(items)
	if items[0]["summary"] != true || items[0]["contextUsage"] != nil {
		t.Fatalf("summary meta=%v", items[0])
	}
	content := items[0]["message"].(map[string]any)["message"].(map[string]any)["content"].([]any)
	call := content[0].(map[string]any)
	if call["name"] != "Read" || call["id"] != "t1" {
		t.Fatalf("tool_use=%v", call)
	}
	if call["startedAt"] != "2026-11-24T06:00:00.000000001Z" {
		t.Fatalf("startedAt lost: %v", call["startedAt"])
	}
	input, ok := call["input"].(map[string]any)
	if !ok || input["path"] != "/tmp/x" || input["content"] != nil {
		t.Fatalf("title input=%v", call["input"])
	}
	bashInput, ok := content[1].(map[string]any)["input"].(map[string]any)
	if !ok {
		t.Fatalf("bash input missing: %v", content[1])
	}
	cmd, _ := bashInput["command"].(string)
	if !strings.HasPrefix(cmd, "echo hi ") || !strings.HasSuffix(cmd, "…") || len([]rune(cmd)) > historyWireToolInputRunes+1 {
		t.Fatalf("command not trimmed: %q", cmd)
	}
	result := items[1]["message"].(map[string]any)["message"].(map[string]any)["content"].([]any)[0].(map[string]any)
	if result["tool_use_id"] != "t1" || result["content"] != nil || result["images"] != nil {
		t.Fatalf("tool_result=%v", result)
	}
	if result["durationMs"] != 1234 {
		t.Fatalf("durationMs lost: %v", result["durationMs"])
	}
	if strings.Contains(fmt.Sprint(items), huge[:32]) {
		t.Fatal("payload still present after slim")
	}
}

func TestSlimToolUseInputForWirePrefersReason(t *testing.T) {
	t.Parallel()
	got := slimToolUseInputForWire(map[string]any{
		"args": map[string]any{
			"type":   "text",
			"text":   "例行无新正文很长也没关系",
			"reason": "向用户汇报本轮例行结果",
		},
		"toolName":           "Reply",
		"providerIdentifier": "autoai-host",
	})
	if len(got) != 1 || got["reason"] != "向用户汇报本轮例行结果" {
		t.Fatalf("want only reason, got %#v", got)
	}
	flat := slimToolUseInputForWire(map[string]any{
		"reason": "查一下日志",
		"path":   "/tmp/a",
	})
	if flat["reason"] != "查一下日志" || flat["path"] != nil {
		t.Fatalf("flat reason wins: %#v", flat)
	}
}

func TestSlimHistoryMessagesForWireSetsToolTitle(t *testing.T) {
	t.Parallel()
	items := []map[string]any{
		{
			"runId": "main",
			"index": 0,
			"message": map[string]any{
				"type": "assistant",
				"message": map[string]any{
					"role": "assistant",
					"content": []any{
						map[string]any{
							"type": "tool_use",
							"id":   "t1",
							"name": "Bash",
							"input": map[string]any{
								"reason":  "找级联服务代码",
								"command": "cd ~/project && grep Cascade",
							},
						},
					},
				},
			},
		},
	}
	SlimHistoryMessagesForWire(items)
	call := items[0]["message"].(map[string]any)["message"].(map[string]any)["content"].([]any)[0].(map[string]any)
	if call["title"] != "找级联服务代码" {
		t.Fatalf("title=%v call=%#v", call["title"], call)
	}
}

// TestCompactSlotsToHistoryMessagesFields 回放快照条目带 runId / index / ts / messageStage / agentName / turnId。
func TestCompactSlotsToHistoryMessagesFields(t *testing.T) {
	byRun, err := rebuildCompactedReplaySlotsByRun([]SessionEventRecord{
		deltaRecord(t, 1, "main", "message_added", 0, "a"),
	})
	if err != nil {
		t.Fatal(err)
	}
	items := CompactSlotsToHistoryMessages(byRun["main"])
	if len(items) != 1 {
		t.Fatalf("items=%d", len(items))
	}
	item := items[0]
	for key, want := range map[string]any{"runId": "main", "index": 0, "messageStage": "normal", "agentName": "u1", "turnId": "t1"} {
		if fmt.Sprint(item[key]) != fmt.Sprint(want) {
			t.Fatalf("%s=%v want %v (item=%v)", key, item[key], want, item)
		}
	}
	if item["ts"] == "" || item["message"] == nil {
		t.Fatalf("item=%v", item)
	}
}

func TestCompactSlotsCopiesBeat(t *testing.T) {
	env := wsx.Envelope{
		ProtocolVersion: 3,
		EventID:         "e-beat",
		SessionID:       "s1",
		TurnID:          "t1",
		RunID:           "main",
		Seq:             1,
		Timestamp:       time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC),
		AgentName:       "u1",
		Kind:            "delta",
		Type:            "conversation.delta",
		Data: map[string]any{
			"action":           "message_added",
			"index":            0,
			"scheduledTrigger": true,
			"beat":             "intro",
			"message": map[string]any{
				"type":    "user",
				"message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "开工"}}},
			},
		},
	}
	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	byRun, err := rebuildCompactedReplaySlotsByRun([]SessionEventRecord{
		{ID: env.EventID, SessionID: "s1", EventType: env.Type, PayloadJSON: string(raw)},
	})
	if err != nil {
		t.Fatal(err)
	}
	items := CompactSlotsToHistoryMessages(byRun["main"])
	if len(items) != 1 {
		t.Fatalf("items=%d", len(items))
	}
	if items[0]["scheduledTrigger"] != true || items[0]["beat"] != "intro" {
		t.Fatalf("item=%v", items[0])
	}
}

// TestSliceCompactedReplayRange 默认取最近一页；before / after 按 main 消息下标翻页。
func TestSliceCompactedReplayRange(t *testing.T) {
	cases := []struct {
		before, after string
		start, end    int
		hasMore       bool
	}{
		{"", "", 7, 10, true},
		{"7", "", 4, 7, true},
		{"2", "", 0, 2, false},
		{"", "6", 7, 10, false},
		{"", "1", 2, 5, true},
	}
	for _, c := range cases {
		start, end, hasMore, err := sliceCompactedReplayRange(10, 3, c.before, c.after)
		if err != nil {
			t.Fatal(err)
		}
		if start != c.start || end != c.end || hasMore != c.hasMore {
			t.Fatalf("before=%q after=%q got %d,%d,%v want %d,%d,%v", c.before, c.after, start, end, hasMore, c.start, c.end, c.hasMore)
		}
	}
	if _, _, _, err := sliceCompactedReplayRange(10, 3, "x", ""); err == nil {
		t.Fatal("bad before must fail")
	}
}
