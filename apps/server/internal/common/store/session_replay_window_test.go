package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"

	"autoai/agent/internal/common/wsx"
	"autoai/agent/internal/testdb"
)

// replayFixture 一套回放测试数据：库、历史服务、登录用户与会话。
type replayFixture struct {
	store     *Store
	history   *SessionHistory
	user      string
	sessionID string
	seq       int
}

func newReplayFixture(t *testing.T) *replayFixture {
	t.Helper()
	s := NewFromDB(testdb.OpenDB(t))
	suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
	return &replayFixture{
		store:     s,
		history:   NewSessionHistory(s),
		user:      "replay-" + suffix,
		sessionID: "replay-" + suffix + "-s",
	}
}

// push 写入一条会话事件；payload 只带断言需要的字段。
func (f *replayFixture) push(t *testing.T, typ, runID string, data map[string]any) {
	t.Helper()
	f.seq++
	env := wsx.Envelope{
		ProtocolVersion: wsx.ProtocolVersion,
		EventID:         fmt.Sprintf("%s-%d", f.sessionID, f.seq),
		SessionID:       f.sessionID,
		OwnerUserID:     f.user,
		RunID:           runID,
		Seq:             f.seq,
		// 事件按秒递增：库里 created_at 是 RFC3339Nano 文本，排序靠字典序，秒级间隔保证顺序稳定。
		Timestamp: time.Date(2026, 2, 1, 0, 0, f.seq, 0, time.UTC),
		Kind:      "delta",
		Type:      typ,
		Data:      data,
	}
	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.PersistSessionEvent(context.Background(), env, string(raw)); err != nil {
		t.Fatal(err)
	}
}

func (f *replayFixture) delta(t *testing.T, action string, index int, text string) {
	t.Helper()
	if action == "message_removed" {
		f.push(t, "item.removed", "main", map[string]any{"index": index})
		return
	}
	f.push(t, "item.completed", "main", map[string]any{
		"itemId":   fmt.Sprintf("item-%d", index),
		"index":    index,
		"itemKind": "assistant",
		"message": map[string]any{
			"type":    "assistant",
			"message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": text}}},
		},
	})
}

// seedMessages 写入 count 条主时间线消息，第 5 条最后被改写；
// 每 50 条夹一条插件调用与一条回合边界，模拟真实事件构成。
func (f *replayFixture) seedMessages(t *testing.T, count int) {
	t.Helper()
	for i := 0; i < count; i++ {
		f.delta(t, "message_added", i, "m"+strconv.Itoa(i))
		if i%50 != 0 {
			continue
		}
		f.push(t, "plugin.call", "main", map[string]any{
			"phase":  "result",
			"action": "BrowserAct",
			"output": map[string]any{"content": "x"},
		})
		f.push(t, "turn.terminal", "main", map[string]any{
			"status": "succeeded",
			"sessionUsage": map[string]any{
				"totalTokens": 1000 * (i + 1), "inputTokens": 500, "outputTokens": 500,
				"cacheReadTokens": 0, "cacheCreationTokens": 0, "activeDurationMs": 10,
			},
		})
	}
	f.delta(t, "message_updated", 5, "m5-updated")
}

func replayTexts(t *testing.T, messages []map[string]any) []string {
	t.Helper()
	out := make([]string, 0, len(messages))
	for _, item := range messages {
		body, _ := item["message"].(map[string]any)
		inner, _ := body["message"].(map[string]any)
		content, _ := inner["content"].([]any)
		text := ""
		for _, raw := range content {
			block, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if value, ok := block["text"].(string); ok {
				text = value
			}
		}
		out = append(out, text)
	}
	return out
}

func assertSameReplayPage(t *testing.T, got, want SessionEventsPage) {
	t.Helper()
	if fmt.Sprint(replayTexts(t, got.Messages)) != fmt.Sprint(replayTexts(t, want.Messages)) {
		t.Fatalf("messages=%v want %v", replayTexts(t, got.Messages), replayTexts(t, want.Messages))
	}
	if got.HasMore != want.HasMore || got.MessageCount != want.MessageCount ||
		got.NextBefore != want.NextBefore || got.NextAfter != want.NextAfter {
		t.Fatalf("page hasMore=%v messageCount=%d nextBefore=%q nextAfter=%q, want %v/%d/%q/%q",
			got.HasMore, got.MessageCount, got.NextBefore, got.NextAfter,
			want.HasMore, want.MessageCount, want.NextBefore, want.NextAfter)
	}
}

// TestLoadCompactedReplayPageByTime 最近一页与上翻按首次出现时间衔接。
func TestLoadCompactedReplayPageByTime(t *testing.T) {
	f := newReplayFixture(t)
	f.seedMessages(t, 300)
	ctx := context.Background()

	latest, err := f.history.LoadCompactedReplayPage(ctx, f.user, f.sessionID, CompactedReplayPageOptions{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if latest.MessageCount != 300 || len(latest.Messages) != 100 || !latest.HasMore || latest.NextBefore == "" {
		t.Fatalf("latest count=%d messages=%d hasMore=%v nextBefore=%q",
			latest.MessageCount, len(latest.Messages), latest.HasMore, latest.NextBefore)
	}
	texts := replayTexts(t, latest.Messages)
	if texts[0] != "m200" || texts[len(texts)-1] != "m299" {
		t.Fatalf("latest window=%v", texts)
	}

	older, err := f.history.LoadCompactedReplayPage(ctx, f.user, f.sessionID, CompactedReplayPageOptions{
		Limit: 100, Before: latest.NextBefore,
	})
	if err != nil {
		t.Fatal(err)
	}
	olderTexts := replayTexts(t, older.Messages)
	if olderTexts[0] != "m100" || olderTexts[len(olderTexts)-1] != "m199" {
		t.Fatalf("older window=%v", olderTexts)
	}
	if !older.HasMore {
		t.Fatal("older page should still have more")
	}
}

// TestLoadCompactedReplayPageWindowKeepsUsage 窗口读取仍带最近一次回合边界的 Context 明细。
func TestLoadCompactedReplayPageWindowKeepsUsage(t *testing.T) {
	f := newReplayFixture(t)
	f.seedMessages(t, 20)
	detail := map[string]any{
		"percentage":   12,
		"totalTokens":  24000,
		"rawMaxTokens": 200000,
		"categories": []any{
			map[string]any{"name": "Conversation", "tokens": 24000, "color": "rgb(1,2,3)"},
		},
	}
	f.push(t, "session.meta", "main", map[string]any{"contextUsage": detail})

	page, err := f.history.LoadCompactedReplayPage(context.Background(), f.user, f.sessionID, CompactedReplayPageOptions{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	usage, ok := page.ContextUsage.(map[string]any)
	if !ok || fmt.Sprint(usage["totalTokens"]) != "24000" {
		t.Fatalf("contextUsage=%v", page.ContextUsage)
	}
}

// TestLoadRecentContextUsageSkipsReplayPage 面板占用只读回合边界，不依赖 compact 回放页。
func TestLoadRecentContextUsageSkipsReplayPage(t *testing.T) {
	f := newReplayFixture(t)
	f.seedMessages(t, 80)
	detail := map[string]any{
		"percentage":   9,
		"totalTokens":  18000,
		"rawMaxTokens": 200000,
		"categories": []any{
			map[string]any{"name": "Conversation", "tokens": 18000, "color": "rgb(1,2,3)"},
		},
	}
	f.push(t, "session.meta", "main", map[string]any{"contextUsage": detail})

	usage, err := f.history.LoadRecentContextUsage(context.Background(), f.user, f.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	row, ok := usage.(map[string]any)
	if !ok || fmt.Sprint(row["totalTokens"]) != "18000" {
		t.Fatalf("contextUsage=%v", usage)
	}
	if !ContextUsageHasCategories(usage) {
		t.Fatal("expected categories")
	}
}

// TestLoadModelContextViewUsesRecentPage 用量面板只取最近几条摘要，条数仍报全量。
func TestLoadModelContextViewUsesRecentPage(t *testing.T) {
	f := newReplayFixture(t)
	f.seedMessages(t, 80)
	detail := map[string]any{
		"percentage":   9,
		"totalTokens":  18000,
		"rawMaxTokens": 200000,
		"categories": []any{
			map[string]any{"name": "Conversation", "tokens": 18000, "color": "rgb(1,2,3)"},
		},
	}
	f.push(t, "session.meta", "main", map[string]any{"contextUsage": detail})

	view, err := f.history.LoadModelContextView(context.Background(), f.user, f.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if view.MessageCount != 80 {
		t.Fatalf("messageCount=%d want 80", view.MessageCount)
	}
	if len(view.Messages) != contextUsageMessageSummaryLimit {
		t.Fatalf("messages=%d want %d (Context 页签近期详情条数)", len(view.Messages), contextUsageMessageSummaryLimit)
	}
	usage, ok := view.ContextUsage.(map[string]any)
	if !ok || fmt.Sprint(usage["totalTokens"]) != "18000" {
		t.Fatalf("contextUsage=%v", view.ContextUsage)
	}
}

// TestLoadCompactedReplayPageKeepsLatestWindowAfterRemoved 撤回中间一条不挡住最近一页窗口读。
func TestLoadCompactedReplayPageKeepsLatestWindowAfterRemoved(t *testing.T) {
	f := newReplayFixture(t)
	f.seedMessages(t, 300)
	ctx := context.Background()
	f.delta(t, "message_removed", 3, "")

	got, err := f.history.LoadCompactedReplayPage(ctx, f.user, f.sessionID, CompactedReplayPageOptions{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	// MessageCount 取 max(index)+1，撤回不压低计数；窗口仍是最近 20 条存活消息。
	if got.MessageCount != 300 || len(got.Messages) != 20 || !got.HasMore {
		t.Fatalf("page count=%d messages=%d hasMore=%v", got.MessageCount, len(got.Messages), got.HasMore)
	}
	texts := replayTexts(t, got.Messages)
	if texts[0] != "m280" || texts[len(texts)-1] != "m299" {
		t.Fatalf("latest window=%v", texts)
	}
}

// TestLoadCompactedReplayPageWallClockAfterIndexReuse 同一 index 被后写覆盖时，按新一代 message_added 墙钟进最近页。
func TestLoadCompactedReplayPageWallClockAfterIndexReuse(t *testing.T) {
	f := newReplayFixture(t)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		f.seq++
		env := wsx.Envelope{
			ProtocolVersion: wsx.ProtocolVersion,
			EventID:         fmt.Sprintf("%s-old-%d", f.sessionID, i),
			SessionID:       f.sessionID,
			OwnerUserID:     f.user,
			RunID:           "main",
			Seq:             f.seq,
			Timestamp:       time.Date(2026, 11, 3, 1, 40, i, 0, time.UTC),
			Kind:            "delta",
			Type:            "item.completed",
			Data: map[string]any{
				"action": "message_added", "index": i, "messageStage": "normal",
				"message": map[string]any{
					"type": "user",
					"message": map[string]any{
						"role": "user", "content": []any{map[string]any{"type": "text", "text": "old-" + strconv.Itoa(i)}},
					},
				},
			},
		}
		raw, err := json.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.store.PersistSessionEvent(ctx, env, string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	// 模拟 compact 后 index 从 0 重写：同下标新内容、更晚墙钟。
	for i := 0; i < 5; i++ {
		f.seq++
		env := wsx.Envelope{
			ProtocolVersion: wsx.ProtocolVersion,
			EventID:         fmt.Sprintf("%s-reuse-%d", f.sessionID, i),
			SessionID:       f.sessionID,
			OwnerUserID:     f.user,
			RunID:           "main",
			Seq:             f.seq,
			Timestamp:       time.Date(2026, 11, 3, 3, 10, i, 0, time.UTC),
			Kind:            "delta",
			Type:            "item.completed",
			Data: map[string]any{
				"action": "message_added", "index": i, "messageStage": "normal",
				"message": map[string]any{
					"type": "user",
					"message": map[string]any{
						"role": "user", "content": []any{map[string]any{"type": "text", "text": "reuse-" + strconv.Itoa(i)}},
					},
				},
			},
		}
		raw, err := json.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.store.PersistSessionEvent(ctx, env, string(raw)); err != nil {
			t.Fatal(err)
		}
	}

	page, err := f.history.LoadCompactedReplayPage(ctx, f.user, f.sessionID, CompactedReplayPageOptions{Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	texts := replayTexts(t, page.Messages)
	if fmt.Sprint(texts) != fmt.Sprint([]string{"reuse-0", "reuse-1", "reuse-2", "reuse-3", "reuse-4"}) {
		t.Fatalf("latest after reuse=%v", texts)
	}
}

// TestLoadCompactedReplayPageWallClockDespiteIndexSkew compact 后低 index 新消息仍按墙上时钟排在最近。
func TestLoadCompactedReplayPageWallClockDespiteIndexSkew(t *testing.T) {
	f := newReplayFixture(t)
	ctx := context.Background()
	// 旧高 index（较早墙上时钟）
	for i := 0; i < 5; i++ {
		f.seq++
		env := wsx.Envelope{
			ProtocolVersion: wsx.ProtocolVersion,
			EventID:         fmt.Sprintf("%s-old-%d", f.sessionID, i),
			SessionID:       f.sessionID,
			OwnerUserID:     f.user,
			RunID:           "main",
			Seq:             f.seq,
			Timestamp:       time.Date(2026, 11, 3, 1, 40, i, 0, time.UTC),
			Kind:            "delta",
			Type:            "item.completed",
			Data: map[string]any{
				"action": "message_added", "index": 10000 + i, "messageStage": "normal",
				"message": map[string]any{
					"type": "user",
					"message": map[string]any{
						"role": "user", "content": []any{map[string]any{"type": "text", "text": "old-" + strconv.Itoa(i)}},
					},
				},
			},
		}
		raw, err := json.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.store.PersistSessionEvent(ctx, env, string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	// 新低 index（更晚墙上时钟，模拟 compact 后 index 回落）
	for i := 0; i < 5; i++ {
		f.seq++
		env := wsx.Envelope{
			ProtocolVersion: wsx.ProtocolVersion,
			EventID:         fmt.Sprintf("%s-new-%d", f.sessionID, i),
			SessionID:       f.sessionID,
			OwnerUserID:     f.user,
			RunID:           "main",
			Seq:             f.seq,
			Timestamp:       time.Date(2026, 11, 3, 2, 30, i, 0, time.UTC),
			Kind:            "delta",
			Type:            "item.completed",
			Data: map[string]any{
				"action": "message_added", "index": 9000 + i, "messageStage": "normal",
				"message": map[string]any{
					"type": "user",
					"message": map[string]any{
						"role": "user", "content": []any{map[string]any{"type": "text", "text": "new-" + strconv.Itoa(i)}},
					},
				},
			},
		}
		raw, err := json.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.store.PersistSessionEvent(ctx, env, string(raw)); err != nil {
			t.Fatal(err)
		}
	}

	page, err := f.history.LoadCompactedReplayPage(ctx, f.user, f.sessionID, CompactedReplayPageOptions{Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	texts := replayTexts(t, page.Messages)
	if fmt.Sprint(texts) != fmt.Sprint([]string{"new-0", "new-1", "new-2", "new-3", "new-4"}) {
		t.Fatalf("latest by wall clock=%v", texts)
	}
	older, err := f.history.LoadCompactedReplayPage(ctx, f.user, f.sessionID, CompactedReplayPageOptions{
		Limit: 5, Before: page.NextBefore,
	})
	if err != nil {
		t.Fatal(err)
	}
	olderTexts := replayTexts(t, older.Messages)
	if fmt.Sprint(olderTexts) != fmt.Sprint([]string{"old-0", "old-1", "old-2", "old-3", "old-4"}) {
		t.Fatalf("older by wall clock=%v", olderTexts)
	}
}

// TestSessionReplayPlan 回放前置：干净会话可按下标直读，条数随写入更新（缓存按写入作废）。
func TestSessionReplayPlan(t *testing.T) {
	f := newReplayFixture(t)
	f.seedMessages(t, 5)
	ctx := context.Background()

	plan, err := f.store.SessionReplayPlan(ctx, f.sessionID)
	if err != nil || plan.needsRebuild || plan.messageCount != 6 {
		t.Fatalf("clean plan=%+v err=%v", plan, err)
	}
	// 再写一条新下标：缓存作废，条数跟着变。
	f.delta(t, "message_added", 6, "m6")
	if plan, err = f.store.SessionReplayPlan(ctx, f.sessionID); err != nil || plan.messageCount != 7 {
		t.Fatalf("after write plan=%+v err=%v", plan, err)
	}

	f.delta(t, "message_removed", 2, "")
	if plan, err = f.store.SessionReplayPlan(ctx, f.sessionID); err != nil || !plan.needsRebuild {
		t.Fatalf("removed plan=%+v err=%v", plan, err)
	}

	gap := newReplayFixture(t)
	gap.seedMessages(t, 5)
	gap.delta(t, "message_added", 9, "hole")
	if plan, err = gap.store.SessionReplayPlan(ctx, gap.sessionID); err != nil || !plan.needsRebuild {
		t.Fatalf("gap plan=%+v err=%v", plan, err)
	}
}

// TestLoadCompactedReplayPageRequiresOwner 只有会话主人能读回放页。
func TestLoadCompactedReplayPageRequiresOwner(t *testing.T) {
	f := newReplayFixture(t)
	f.seedMessages(t, 5)
	if _, err := f.history.LoadCompactedReplayPage(context.Background(), f.user+"-other", f.sessionID, CompactedReplayPageOptions{Limit: 10}); err == nil {
		t.Fatal("non-owner replay must fail")
	}
}

// TestLoadCompactedReplayPageEmptySession 尚无 item.completed 时回放为空页，不把 sql.ErrNoRows 冒成 500。
func TestLoadCompactedReplayPageEmptySession(t *testing.T) {
	f := newReplayFixture(t)
	ctx := context.Background()
	f.push(t, "turn.terminal", "main", map[string]any{"status": "failed", "reason": "cursor API key"})
	max, err := f.store.MaxMainSessionDeltaIndex(ctx, f.sessionID)
	if err != nil || max != -1 {
		t.Fatalf("max=%d err=%v", max, err)
	}
	page, err := f.history.LoadCompactedReplayPage(ctx, f.user, f.sessionID, CompactedReplayPageOptions{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if page.MessageCount != 0 || len(page.Messages) != 0 || page.HasMore {
		t.Fatalf("empty page=%+v messages=%d", page, len(page.Messages))
	}
}

// TestLoadRuntimeContextUsesLatestCheckpointTail 冷启动只读最后检查点及其后事件，结果与全量一致。
func TestLoadRuntimeContextUsesLatestCheckpointTail(t *testing.T) {
	f := newReplayFixture(t)
	ctx := context.Background()
	f.delta(t, "message_added", 0, "old-q")
	f.delta(t, "message_added", 1, "old-a")
	f.push(t, ContextCheckpointEvent, "main", map[string]any{
		"fromIndex": 2,
		"messages": []any{
			map[string]any{
				"type":    "user",
				"message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "summary"}}},
			},
		},
	})
	f.delta(t, "message_added", 2, "new-q")
	f.delta(t, "message_added", 3, "new-a")

	tail, err := f.store.ListSessionEventsForRuntimeContext(ctx, f.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tail) != 3 {
		t.Fatalf("tail events=%d want 3 (checkpoint+2)", len(tail))
	}
	all, err := f.store.ListSessionEvents(ctx, f.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) <= len(tail) {
		t.Fatalf("full=%d tail=%d", len(all), len(tail))
	}

	got, err := f.history.LoadRuntimeContext(ctx, f.user, f.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	want, err := RebuildRuntimeContext(all)
	if err != nil {
		t.Fatal(err)
	}
	if got.NextIndex != want.NextIndex {
		t.Fatalf("NextIndex=%d want %d", got.NextIndex, want.NextIndex)
	}
	assertTexts(t, messageTexts(t, got.Messages), messageTexts(t, want.Messages)...)
}

// TestResolveSessionUsageReadsRecentBoundary 用量取自最近回合边界，不必展开整份历史。
func TestResolveSessionUsageReadsRecentBoundary(t *testing.T) {
	f := newReplayFixture(t)
	f.seedMessages(t, 120)
	envelopes, err := f.history.RecentTurnBoundaryEnvelopes(context.Background(), f.user, f.sessionID, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(envelopes) == 0 {
		t.Fatal("no turn boundary envelopes")
	}
	full, err := f.history.LoadEvents(context.Background(), f.user, f.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(envelopes) > len(full.Envelopes) {
		t.Fatalf("recent=%d full=%d", len(envelopes), len(full.Envelopes))
	}
}
