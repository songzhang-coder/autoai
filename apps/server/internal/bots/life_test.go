package bots

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/testdb"
)

func TestWakePrompt(t *testing.T) {
	emptyWant := standingWakeText
	if wakePrompt("") != emptyWant {
		t.Fatalf("empty=%q", wakePrompt(""))
	}
	if wakePrompt(standingWakeText) != emptyWant {
		t.Fatalf("standing=%q", wakePrompt(standingWakeText))
	}
	got := wakePrompt(" 巡检 ")
	want := standingWakeText + "\n本轮焦点：巡检"
	if got != want {
		t.Fatalf("got=%q want=%q", got, want)
	}
	view := wakePrompt("长任务结束，ViewSession abc。")
	if !strings.HasPrefix(view, standingWakeText+"\n本轮焦点：") || !strings.Contains(view, "ViewSession abc") || strings.Contains(view, "本轮派工") {
		t.Fatalf("view=%q", view)
	}
}

func TestNextParkUsesWorkClock(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	work := now.Add(30 * time.Minute).Format(time.RFC3339Nano)
	until, beat := nextPark(store.Bot{
		WakeText:   `{"assistant":"30分钟后查活"}`,
		NextWakeAt: work,
	}, now)
	if beat != wakeBeat || until.Format(time.RFC3339Nano) != work {
		t.Fatalf("future work: until=%v beat=%q", until, beat)
	}
	until, beat = nextPark(store.Bot{
		WakeText:   `{"assistant":"查活","task:w1":"长任务结束"}`,
		NextWakeAt: work,
	}, now)
	if beat != wakeBeat || !until.Equal(now) {
		t.Fatalf("urgent park: until=%v beat=%q", until, beat)
	}
}

func TestPickScheduled(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	text, beat := pickScheduled(store.Bot{}, now)
	if beat != "" || text != "" {
		t.Fatalf("idle: beat=%q text=%q", beat, text)
	}
	promised := "6小时后核 PROGRESS"
	text, beat = pickScheduled(store.Bot{
		WakeText:   `{"assistant":"` + promised + `"}`,
		NextWakeAt: now.Add(-time.Minute).Format(time.RFC3339Nano),
	}, now)
	if beat != wakeBeat || !strings.Contains(text, promised) {
		t.Fatalf("work due: beat=%q text=%q", beat, text)
	}
	text, beat = pickScheduled(store.Bot{
		WakeText: `{"assistant":"例行扫","im-proxy":"示例丙：新稿"}`,
	}, now)
	if beat != wakeBeat || !strings.Contains(text, "示例丙") {
		t.Fatalf("urgent plugin: beat=%q text=%q", beat, text)
	}
}

func TestParseSleep(t *testing.T) {
	until, text, cancel, err := parseSleep(map[string]any{"seconds": 0.0, "text": "停"})
	if err != nil || !cancel || text != "停" || until != "" {
		t.Fatalf("cancel=%v until=%q text=%q err=%v", cancel, until, text, err)
	}
	until, text, cancel, err = parseSleep(map[string]any{"seconds": 60.0, "text": "巡检"})
	if err != nil || cancel || text != "巡检" {
		t.Fatalf("seconds err=%v cancel=%v text=%q", err, cancel, text)
	}
	got, err := time.Parse(time.RFC3339Nano, until)
	if err != nil || got.Before(time.Now().UTC()) {
		t.Fatalf("until=%q err=%v", until, err)
	}
	want := time.Date(2026, 12, 20, 9, 37, 0, 0, time.UTC)
	until, text, cancel, err = parseSleep(map[string]any{"until": "2026-12-20T09:37:00Z", "text": "下一件"})
	if err != nil || cancel || text != "下一件" {
		t.Fatalf("until parse err=%v cancel=%v text=%q", err, cancel, text)
	}
	got, err = time.Parse(time.RFC3339Nano, until)
	if err != nil || !got.Equal(want) {
		t.Fatalf("until=%q want=%v", until, want)
	}
	if _, _, _, err := parseSleep(map[string]any{"until": "not-a-time"}); !errors.Is(err, errBadUntil) {
		t.Fatalf("bad until err=%v", err)
	}
	until, text, cancel, err = parseSleep(map[string]any{"prompt": "ViewSession s1"})
	if err != nil || cancel || text != "ViewSession s1" {
		t.Fatalf("prompt alias err=%v cancel=%v text=%q", err, cancel, text)
	}
	got, err = time.Parse(time.RFC3339Nano, until)
	if err != nil || got.Before(time.Now().UTC().Add(5*time.Hour)) {
		t.Fatalf("default wake until=%q", until)
	}
}

func TestParseCron(t *testing.T) {
	clear, entry, err := parseCron(map[string]any{"clear": true})
	if err != nil || !clear {
		t.Fatalf("clear=%v err=%v", clear, err)
	}
	clear, entry, err = parseCron(map[string]any{"expr": "0 9 * * 1-5", "text": "早报", "tz": "Asia/Shanghai"})
	if err != nil || clear || entry.Expr != "0 9 * * 1-5" || entry.Text != "早报" || entry.ID != store.WakeCronDefaultID {
		t.Fatalf("upsert=%+v clear=%v err=%v", entry, clear, err)
	}
	clear, entry, err = parseCron(map[string]any{"id": "standup", "expr": ""})
	if err != nil || clear || entry.ID != "standup" || entry.Expr != "" {
		t.Fatalf("delete id=%+v err=%v", entry, err)
	}
	if _, _, err := parseCron(map[string]any{"expr": "bad"}); err == nil {
		t.Fatal("expected bad expr")
	}
}

func TestCronPersistsAcrossConsumeScheduled(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "cron-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	if err := m.Cron(ctx, user, sid, map[string]any{
		"id":   "standup",
		"expr": "0 9 * * 1-5",
		"tz":   "Asia/Shanghai",
		"text": "工作日早报",
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	entries := store.ParseWakeCron(got.WakeCron)
	if len(entries) != 1 || entries[0].Text != "工作日早报" {
		t.Fatalf("cron=%+v", entries)
	}
	if got.NextWakeAt == "" {
		t.Fatal("cron must arm next_wake_at")
	}
	armed := got.NextWakeAt
	if _, err := s.ReplaceBotWakeBlock(ctx, user, bot.ID, store.WakeBlockAssistant, "临时跟进", time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	out, beat, err := m.ConsumeScheduled(ctx, user, sid, channelScheduled, "临时跟进", wakeBeat)
	if err != nil {
		t.Fatal(err)
	}
	if beat != wakeBeat || !strings.Contains(out, "临时跟进") {
		t.Fatalf("beat=%q out=%q", beat, out)
	}
	got, err = s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.WakeText != "" {
		t.Fatalf("one-shot blocks must clear: %q", got.WakeText)
	}
	if len(store.ParseWakeCron(got.WakeCron)) != 1 {
		t.Fatalf("cron must survive consume: %q", got.WakeCron)
	}
	if got.NextWakeAt == "" {
		t.Fatal("consume must re-arm from cron")
	}
	if got.NextWakeAt == armed {
		// 允许相同（仍指向同一档）；只要非空即可。
	}
	if err := m.EnsureWake(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	got2, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got2.NextWakeAt != got.NextWakeAt {
		t.Fatalf("EnsureWake must keep armed cron alarm: %q → %q", got.NextWakeAt, got2.NextWakeAt)
	}
}

func TestEnsureWakeUsesCronBeforeDefault(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "ensure-cron-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetBotWakeCron(ctx, user, bot.ID, store.EncodeWakeCron([]store.WakeCronEntry{{
		ID: "standup", Expr: "0 9 * * *", TZ: "UTC", Text: "早报",
	}})); err != nil {
		t.Fatal(err)
	}
	// SetBotWakeCron 在无一次块时只按 cron 拨；清掉再测 EnsureWake。
	if _, err := s.SetBotWakeAt(ctx, user, bot.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := m.EnsureWake(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	cronNext := store.NextCronWakeAt(got.WakeCron, time.Now().UTC())
	if got.NextWakeAt == "" || got.NextWakeAt != cronNext {
		t.Fatalf("EnsureWake cron next=%q want=%q", got.NextWakeAt, cronNext)
	}
}

func TestStageSleepCommitsAfterTurn(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "stage-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}

	if err := m.StageSleep(ctx, user, sid, map[string]any{"seconds": 1.0, "text": "续写方案二"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil || got.NextWakeAt != "" || got.WakeText != "" {
		t.Fatalf("staged must not write yet: %+v err=%v", got, err)
	}
	if err := m.CommitSleep(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	got, err = s.GetBot(ctx, user, bot.ID)
	if err != nil || got.NextWakeAt == "" || store.BotWakeFocus(got.WakeText) != "续写方案二" {
		t.Fatalf("commit=%+v err=%v", got, err)
	}
	at, err := time.Parse(time.RFC3339Nano, got.NextWakeAt)
	if err != nil || at.Before(time.Now().UTC()) {
		t.Fatalf("until=%v", got.NextWakeAt)
	}
	if err := m.CommitSleep(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	got2, err := s.GetBot(ctx, user, bot.ID)
	if err != nil || got2.WakeText != got.WakeText || got2.NextWakeAt != got.NextWakeAt {
		t.Fatalf("second commit changed wake: %+v vs %+v", got2, got)
	}
}

func TestSleepEnsureAndPause(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &promptStub{}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "life-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}

	if err := m.Sleep(ctx, user, "other-"+user, map[string]any{"text": "x"}); !errors.Is(err, errAssistantSleep) {
		t.Fatalf("other session err=%v", err)
	}
	if err := m.Sleep(ctx, user, sid, map[string]any{"seconds": 0.0, "text": "下一件"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil || got.NextWakeAt != "" || got.WakeText != "" {
		t.Fatalf("cancel sleep=%+v err=%v", got, err)
	}
	if err := m.EnsureWake(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	got, err = s.GetBot(ctx, user, bot.ID)
	if err != nil || got.NextWakeAt != "" || got.WakeText != "" {
		t.Fatalf("ensure leaves work clock empty: %+v err=%v", got, err)
	}

	until := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
	if _, err := s.ReplaceBotWakeBlock(ctx, user, bot.ID, store.WakeBlockAssistant, "巡检", until); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetBotStatus(ctx, user, bot.ID, store.BotStatusPaused); err != nil {
		t.Fatal(err)
	}
	if err := m.AllowWake(ctx, user, sid); !errors.Is(err, errPaused) {
		t.Fatalf("paused allow=%v", err)
	}
	m.tick(ctx)
	if got := promptsForSession(rt.prompt, sid); len(got) != 0 {
		t.Fatalf("paused enqueue=%+v", got)
	}
	if _, err := s.SetBotStatus(ctx, user, bot.ID, store.BotStatusRunning); err != nil {
		t.Fatal(err)
	}
	if err := m.AllowWake(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	m.tick(ctx)
	rt.prompt = promptsForSession(rt.prompt, sid)
	if len(rt.prompt) != 1 || rt.prompt[0].Beat != wakeBeat || rt.prompt[0].SessionID != sid {
		t.Fatalf("wake prompt=%+v", rt.prompt)
	}
	if rt.prompt[0].Text != standingWakeText+"\n本轮焦点：巡检" {
		t.Fatalf("wake text=%q", rt.prompt[0].Text)
	}
}

func TestReportTaskWakesMain(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &promptStub{}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "task-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	mainID := "main-" + user
	workID := "work-" + user
	for _, sid := range []string{mainID, workID} {
		if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, mainID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionBotID(ctx, user, workID, bot.ID); err != nil {
		t.Fatal(err)
	}

	if err := m.ReportTask(ctx, user, mainID, kernel.TaskReportEnded); err != nil {
		t.Fatal(err)
	}
	if len(rt.prompt) != 0 {
		t.Fatalf("main report=%+v", rt.prompt)
	}
	if err := m.ReportTask(ctx, user, "plain-"+user, kernel.TaskReportEnded); err != nil {
		t.Fatal(err)
	}
	if len(rt.prompt) != 0 {
		t.Fatalf("plain report=%+v", rt.prompt)
	}
	if err := m.ReportTask(ctx, user, workID, kernel.TaskReportEnded); err != nil {
		t.Fatal(err)
	}
	// 有事醒：写 task 块后立刻 kick，与 IM 入站（AppendWake）同路。
	if got := promptsForSession(rt.prompt, mainID); len(got) != 1 || got[0].Beat != wakeBeat || !strings.Contains(got[0].Text, "ViewSession "+workID) {
		t.Fatalf("task report must kick the main session once: %+v", rt.prompt)
	}
	if got := taskBlockText(t, s, user, bot.ID, workID); got != "ViewSession "+workID+"。" {
		t.Fatalf("task block=%q", got)
	}

	if err := m.ReportTask(ctx, user, workID, kernel.TaskReportStopped); err != nil {
		t.Fatal(err)
	}
	if got := taskBlockText(t, s, user, bot.ID, workID); got != "ViewSession "+workID+" stopped。" {
		t.Fatalf("stopped block=%q", got)
	}

	if err := m.ReportTask(ctx, user, workID, kernel.TaskReportMaxTurns); err != nil {
		t.Fatal(err)
	}
	if got := taskBlockText(t, s, user, bot.ID, workID); got != "ViewSession "+workID+" max_turns。" {
		t.Fatalf("max_turns block=%q", got)
	}

	if _, err := s.SetBotStatus(ctx, user, bot.ID, store.BotStatusPaused); err != nil {
		t.Fatal(err)
	}
	if err := m.ReportTask(ctx, user, workID, kernel.TaskReportEnded); err != nil {
		t.Fatal(err)
	}
	if got := taskBlockText(t, s, user, bot.ID, workID); got != "ViewSession "+workID+" max_turns。" {
		t.Fatalf("paused must not overwrite task block: %q", got)
	}
}

// 工作会话启动前或运行中出错：父助手也要收到 task 唤醒块，正文带 ViewSession 与 failed。
func TestReportTaskFailedWakesMain(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	rt := &promptStub{}
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "task-failed-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	mainID, workID := "main-"+user, "work-"+user
	for _, sid := range []string{mainID, workID} {
		if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, mainID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionBotID(ctx, user, workID, bot.ID); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = s.ClearBotWake(ctx, user, bot.ID) }()

	if err := m.ReportTask(ctx, user, workID, kernel.TaskReportFailed); err != nil {
		t.Fatal(err)
	}
	got := taskBlockText(t, s, user, bot.ID, workID)
	if got != "ViewSession "+workID+" failed。" {
		t.Fatalf("failed block=%q", got)
	}
	b, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	// 有事醒：失败回报写块后立刻 kick 本尊；投递成功就不需要再靠闹钟。
	if got := promptsForSession(rt.prompt, mainID); len(got) != 1 || got[0].Beat != wakeBeat || !strings.Contains(got[0].Text, "ViewSession "+workID+" failed") {
		t.Fatalf("failed report must kick the main session, prompts=%+v alarm=%q", rt.prompt, b.NextWakeAt)
	}
}

// 长任务结束与IM入站同路：tick 以 wake 入队，正文带 ViewSession。
func TestReportTaskTickWakesMain(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &promptStub{}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "task-dream-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	mainID := "main-" + user
	workID := "work-" + user
	for _, sid := range []string{mainID, workID} {
		if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, mainID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionBotID(ctx, user, workID, bot.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.ReportTask(ctx, user, workID, kernel.TaskReportEnded); err != nil {
		t.Fatal(err)
	}
	m.tick(ctx)
	rt.prompt = promptsForSession(rt.prompt, mainID)
	if len(rt.prompt) != 1 {
		t.Fatalf("tick prompts=%+v", rt.prompt)
	}
	if rt.prompt[0].SessionID != mainID || rt.prompt[0].Beat != wakeBeat {
		t.Fatalf("beat=%q session=%q, want wake on main", rt.prompt[0].Beat, rt.prompt[0].SessionID)
	}
	if !strings.Contains(rt.prompt[0].Text, "ViewSession "+workID) {
		t.Fatalf("text=%q", rt.prompt[0].Text)
	}
}

func taskBlockText(t *testing.T, s *store.Store, user, botID, workID string) string {
	t.Helper()
	got, err := s.GetBot(context.Background(), user, botID)
	if err != nil {
		t.Fatal(err)
	}
	return store.ParseWakeBlocks(got.WakeText)[wakeBlockTaskPref+workID]
}

func TestReportTaskMergesFocusIntoBlocks(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &promptStub{}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "busy-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	mainID := "main-" + user
	workID := "work-" + user
	work2 := "work2-" + user
	for _, sid := range []string{mainID, workID, work2} {
		if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, mainID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionBotID(ctx, user, workID, bot.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionBotID(ctx, user, work2, bot.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.ReportTask(ctx, user, workID, kernel.TaskReportEnded); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	focus := store.BotWakeFocus(got.WakeText)
	if !strings.Contains(focus, "ViewSession "+workID) {
		t.Fatalf("wake=%+v focus=%q", got, focus)
	}
	if kicked := promptsForSession(rt.prompt, mainID); len(kicked) != 1 || kicked[0].Beat != wakeBeat {
		t.Fatalf("task report must kick the main session: %+v", rt.prompt)
	}
	if err := m.ReportTask(ctx, user, work2, kernel.TaskReportEnded); err != nil {
		t.Fatal(err)
	}
	got, err = s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	focus = store.BotWakeFocus(got.WakeText)
	if !strings.Contains(focus, "ViewSession "+workID) || !strings.Contains(focus, "ViewSession "+work2) {
		t.Fatalf("busy append lost focus: %+v", got)
	}
}

func TestStageSleepLastWriteWins(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "merge-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	if err := m.StageSleep(ctx, user, sid, map[string]any{"seconds": 1.0, "text": "示例丙：a"}); err != nil {
		t.Fatal(err)
	}
	if err := m.StageSleep(ctx, user, sid, map[string]any{"seconds": 1.0, "text": "示例乙：b"}); err != nil {
		t.Fatal(err)
	}
	if err := m.CommitSleep(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if store.BotWakeFocus(got.WakeText) != "示例乙：b" {
		t.Fatalf("stage sleep must replace: %q", got.WakeText)
	}
}

func TestAppendWakeKeepsFutureAlarmAndKicks(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &promptStub{}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "nudge-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	later := time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)
	if _, err := s.SetBotWakeAt(ctx, user, bot.ID, later); err != nil {
		t.Fatal(err)
	}
	if err := m.AppendWake(ctx, user, sid, "im-proxy", "示例甲：你好"); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.NextWakeAt != later {
		t.Fatalf("append must keep future alarm, got %q want %q", got.NextWakeAt, later)
	}
	if store.ParseWakeBlocks(got.WakeText)["im-proxy"] != "示例甲：你好" {
		t.Fatalf("block=%v", got.WakeText)
	}
	if len(rt.prompt) != 1 || rt.prompt[0].Beat == "" {
		t.Fatalf("append must kick EnqueuePrompt: %+v", rt.prompt)
	}
}

func TestCarryDueWakeKeepsFutureAssistant(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "carry-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	later := time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)
	if _, err := s.SetBotWake(ctx, user, bot.ID, later, store.EncodeWakeBlocks(map[string]string{
		store.WakeBlockAssistant: "15:00 例行扫",
		"im-proxy":               "[IM][私聊] 示例丁（user-d）：代码提测记录",
	})); err != nil {
		t.Fatal(err)
	}
	out, err := m.CarryDueWake(ctx, user, sid, "？")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "？") || !strings.Contains(out, "到期唤醒：") || !strings.Contains(out, "代码提测记录") {
		t.Fatalf("out=%q", out)
	}
	if strings.Contains(out, "15:00 例行扫") {
		t.Fatalf("future assistant focus must stay off the user turn: %q", out)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.NextWakeAt != later {
		t.Fatalf("future alarm=%q", got.NextWakeAt)
	}
	blocks := store.ParseWakeBlocks(got.WakeText)
	if blocks[store.WakeBlockAssistant] != "15:00 例行扫" {
		t.Fatalf("assistant=%v", blocks)
	}
	if _, ok := blocks["im-proxy"]; ok {
		t.Fatalf("due block must be consumed: %v", blocks)
	}
	again, err := m.CarryDueWake(ctx, user, sid, "再问")
	if err != nil {
		t.Fatal(err)
	}
	if again != "再问" {
		t.Fatalf("second turn=%q", again)
	}
}

func TestCommitSleepKeepsPluginAppendSoon(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "commit-append-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	if err := m.StageSleep(ctx, user, sid, map[string]any{"seconds": 3600.0, "text": "等人回"}); err != nil {
		t.Fatal(err)
	}
	if err := m.AppendWake(ctx, user, sid, "im-bot", "[IM][私聊] 示例丙：部署好了吗"); err != nil {
		t.Fatal(err)
	}
	before := time.Now().UTC()
	if err := m.CommitSleep(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(time.RFC3339Nano, got.NextWakeAt)
	if err != nil {
		t.Fatal(err)
	}
	if at.After(before.Add(2 * time.Second)) {
		t.Fatalf("commit sleep must keep plugin append soon, got %v", at)
	}
	blocks := store.ParseWakeBlocks(got.WakeText)
	if blocks[store.WakeBlockAssistant] != "等人回" {
		t.Fatalf("assistant=%q", blocks[store.WakeBlockAssistant])
	}
	if blocks["im-bot"] != "[IM][私聊] 示例丙：部署好了吗" {
		t.Fatalf("plugin=%q", blocks["im-bot"])
	}
}

func TestSleepReplacesAssistantKeepsPlugin(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "append-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	if err := m.AppendWake(ctx, user, sid, "feishu", "插件甲"); err != nil {
		t.Fatal(err)
	}
	if err := m.AppendWake(ctx, user, sid, "feishu", "插件乙"); err != nil {
		t.Fatal(err)
	}
	if err := m.Sleep(ctx, user, sid, map[string]any{"seconds": 30.0, "text": "甲"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Sleep(ctx, user, sid, map[string]any{"seconds": 30.0, "text": "乙"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	focus := store.BotWakeFocus(got.WakeText)
	blocks := store.ParseWakeBlocks(got.WakeText)
	if blocks[store.WakeBlockAssistant] != "乙" {
		t.Fatalf("sleep must replace assistant: %q", blocks[store.WakeBlockAssistant])
	}
	if !strings.Contains(blocks["feishu"], "插件甲") || !strings.Contains(blocks["feishu"], "插件乙") {
		t.Fatalf("plugin append must accumulate: %q", blocks["feishu"])
	}
	if !strings.Contains(focus, "乙") || !strings.Contains(focus, "插件甲") {
		t.Fatalf("focus=%q", focus)
	}
	if err := m.Sleep(ctx, user, sid, map[string]any{"seconds": 0.0}); err != nil {
		t.Fatal(err)
	}
	got, err = s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	blocks = store.ParseWakeBlocks(got.WakeText)
	if _, ok := blocks[store.WakeBlockAssistant]; ok {
		t.Fatalf("cancel must drop assistant: %+v", blocks)
	}
	if got.NextWakeAt == "" || blocks["feishu"] == "" {
		t.Fatalf("cancel must keep plugin block and alarm: %+v", got)
	}
}

func TestMaybeCompressGates(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &promptStub{}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "cmp-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	workID := "work-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, workID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionBotID(ctx, user, workID, bot.ID); err != nil {
		t.Fatal(err)
	}

	if err := m.MaybeCompress(ctx, user, sid, 149_999, wakeBeat); err != nil {
		t.Fatal(err)
	}
	if len(rt.compact) != 0 {
		t.Fatalf("below limit compact=%+v", rt.compact)
	}
	if err := m.MaybeCompress(ctx, user, sid, 150_000, ""); err != nil {
		t.Fatal(err)
	}
	if len(rt.compact) != 0 {
		t.Fatalf("human beat compact=%+v", rt.compact)
	}
	if err := m.MaybeCompress(ctx, user, workID, 400_000, wakeBeat); err != nil {
		t.Fatal(err)
	}
	if len(rt.compact) != 0 {
		t.Fatalf("worker compact=%+v", rt.compact)
	}
	if err := m.MaybeCompress(ctx, user, sid, 150_000, wakeBeat); err != nil {
		t.Fatal(err)
	}
	if len(rt.compact) != 1 || rt.compact[0].sessionID != sid || rt.compact[0].used != 150_000 {
		t.Fatalf("main compact=%+v", rt.compact)
	}
}

func TestConsumeScheduledDreamOnAssistantKeepsWork(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "dream-keep-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	future := time.Now().UTC().Add(3 * time.Hour).Format(time.RFC3339Nano)
	focus := "6小时后核 PROGRESS"
	if _, err := s.ReplaceBotWakeBlock(ctx, user, bot.ID, store.WakeBlockAssistant, focus, future); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.ConsumeScheduled(ctx, user, sid, channelScheduled, "做梦巩固", dreamBeat); !errors.Is(err, errDreamOnAssistant) {
		t.Fatalf("assistant dream=%v", err)
	}
	if err := m.AllowDream(ctx, user, sid); !errors.Is(err, errDreamOnAssistant) {
		t.Fatalf("allow assistant dream=%v", err)
	}
	if err := m.AllowDream(ctx, user, "worker-"+user); err != nil {
		t.Fatalf("worker dream=%v", err)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if store.BotWakeFocus(got.WakeText) != focus {
		t.Fatalf("dream must keep work focus: %q", got.WakeText)
	}
	if got.NextWakeAt != future {
		t.Fatalf("dream must keep work alarm: %q", got.NextWakeAt)
	}
}

func TestConsumeScheduledClearsPromisedWork(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "promised-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	focus := "例行：im-routine-scan"
	if _, err := s.ReplaceBotWakeBlock(ctx, user, bot.ID, store.WakeBlockAssistant, focus, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	out, beat, err := m.ConsumeScheduled(ctx, user, sid, channelScheduled, wakePrompt(focus), wakeBeat)
	if err != nil {
		t.Fatal(err)
	}
	if beat != wakeBeat || !strings.Contains(out, focus) {
		t.Fatalf("promised work must wake: beat=%q out=%q", beat, out)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if store.BotWakeFocus(got.WakeText) != "" || got.NextWakeAt != "" {
		t.Fatalf("work consume must clear blocks: wake=%q at=%q", got.WakeText, got.NextWakeAt)
	}
}

func TestConsumeScheduledSessionDecision(t *testing.T) {
	decision := "我对待决策事项的决定：\n- #542 岗位职责：你是示例项目的负责人，负责所有工作\n按这些决定继续；处理完 Emit decide.done 关闭对应事项。"
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "decide-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReplaceBotWakeBlock(ctx, user, bot.ID, store.WakeBlockAssistant, "等待用户回答待决策 #542", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendBotWakeBlock(ctx, user, bot.ID, "session", decision, ""); err != nil {
		t.Fatal(err)
	}
	out, beat, err := m.ConsumeScheduled(ctx, user, sid, channelScheduled, decision, wakeBeat)
	if err != nil {
		t.Fatal(err)
	}
	if beat != wakeBeat {
		t.Fatalf("beat=%q out=%q", beat, out)
	}
	if strings.Count(out, "我对待决策事项的决定：") != 1 || !strings.Contains(out, "#542") {
		t.Fatalf("out=%q", out)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.WakeText != "" || got.NextWakeAt != "" {
		t.Fatalf("consume must clear blocks and alarm: %+v", got)
	}
}

func TestSleepKeepsEarlierSessionAlarm(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "sleep-session-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = s.ClearBotWake(ctx, user, bot.ID) }()
	early := time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339Nano)
	decision := "我对待决策事项的决定：\n- #542 岗位职责：你是示例项目的负责人，负责所有工作"
	if _, err := s.AppendBotWakeBlock(ctx, user, bot.ID, "session", decision, early); err != nil {
		t.Fatal(err)
	}
	if err := m.Sleep(ctx, user, sid, map[string]any{"seconds": 21600.0, "text": "等待用户回答待决策 #542"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.NextWakeAt != early {
		t.Fatalf("sleep must keep earlier session alarm want=%q got=%q", early, got.NextWakeAt)
	}
	blocks := store.ParseWakeBlocks(got.WakeText)
	if blocks["session"] != decision {
		t.Fatalf("session block=%q", blocks["session"])
	}
	if blocks[store.WakeBlockAssistant] != "等待用户回答待决策 #542" {
		t.Fatalf("assistant block=%q", blocks[store.WakeBlockAssistant])
	}
}

func TestConsumeScheduledMergesPromptAndClears(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "consume-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	if err := m.AppendWake(ctx, user, sid, "im-proxy", "示例戊：情报 9024"); err != nil {
		t.Fatal(err)
	}
	out, beat, err := m.ConsumeScheduled(ctx, user, sid, channelScheduled, standingWakeText, wakeBeat)
	if err != nil {
		t.Fatal(err)
	}
	if beat != wakeBeat {
		t.Fatalf("plugin append beat=%q", beat)
	}
	if !strings.Contains(out, "示例戊：情报 9024") {
		t.Fatalf("out=%q", out)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.WakeText != "" || got.NextWakeAt != "" {
		t.Fatalf("consume must clear blocks and alarm: %+v", got)
	}
}

func TestConsumeScheduledDoesNotDuplicateFocusFromEnqueuePrompt(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "dup-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	taskLine := "长任务结束，ViewSession work-1。ECB ulimit"
	if _, err := s.ReplaceBotWakeBlock(ctx, user, bot.ID, store.WakeBlockAssistant, "等 #389 回滚否", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendBotWakeBlock(ctx, user, bot.ID, wakeBlockTaskPref+"work-1", taskLine, ""); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	enqText, enqBeat := pickScheduled(got, time.Now().UTC())
	if enqBeat != wakeBeat {
		t.Fatalf("enqueue beat=%q", enqBeat)
	}
	out, beat, err := m.ConsumeScheduled(ctx, user, sid, channelScheduled, enqText, enqBeat)
	if err != nil {
		t.Fatal(err)
	}
	if beat != wakeBeat {
		t.Fatalf("beat=%q", beat)
	}
	if strings.Count(out, taskLine) != 1 {
		t.Fatalf("task line duplicated in wake text:\n%s", out)
	}
	if strings.Count(out, "等 #389 回滚否") != 1 {
		t.Fatalf("assistant focus duplicated in wake text:\n%s", out)
	}
}

func TestEnqueueWakeKeepsDueAlarmWhenNoRun(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &emptyRunPromptStub{}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "defer-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	until := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
	if _, err := s.AppendBotWakeBlock(ctx, user, bot.ID, "im-proxy", "示例戊：情报 9024", until); err != nil {
		t.Fatal(err)
	}
	m.tick(ctx)
	rt.prompt = promptsForSession(rt.prompt, sid)
	if len(rt.prompt) != 1 {
		t.Fatalf("enqueue=%+v", rt.prompt)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if store.ParseWakeBlocks(got.WakeText)["im-proxy"] != "示例戊：情报 9024" {
		t.Fatalf("blocks must stay when runId empty: %q", got.WakeText)
	}
	if got.NextWakeAt != until {
		t.Fatalf("empty runId must keep due alarm, got %q want %q", got.NextWakeAt, until)
	}
}

func TestEnqueueWakeSkipsReArmWhenRunning(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &runningPromptStub{}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "busy-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	until := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
	if _, err := s.AppendBotWakeBlock(ctx, user, bot.ID, "im-proxy", "忙时勿踩 sleep", until); err != nil {
		t.Fatal(err)
	}
	rt.running = sid
	m.tick(ctx)
	if got := promptsForSession(rt.prompt, sid); len(got) != 0 {
		t.Fatalf("busy must not enqueue: %+v", got)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.NextWakeAt != until {
		t.Fatalf("busy must keep due alarm, got %q want %q", got.NextWakeAt, until)
	}
	if store.ParseWakeBlocks(got.WakeText)["im-proxy"] != "忙时勿踩 sleep" {
		t.Fatalf("blocks must stay: %q", got.WakeText)
	}
}

func TestEnsureWakeUrgentBlocksNow(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "urgent-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendBotWakeBlock(ctx, user, bot.ID, "im-proxy", "急件", ""); err != nil {
		t.Fatal(err)
	}
	if err := m.EnsureWake(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.NextWakeAt == "" {
		t.Fatal("urgent blocks must arm now")
	}
	at, err := time.Parse(time.RFC3339Nano, got.NextWakeAt)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(at) > time.Minute || at.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("want near now, got %v", at)
	}
}

type emptyRunPromptStub struct {
	promptStub
}

func (p *emptyRunPromptStub) EnqueuePrompt(_ context.Context, req app.PromptEnqueueRequest) (string, error) {
	p.prompt = append(p.prompt, req)
	return "", nil
}

type runningPromptStub struct {
	promptStub
	running string
}

func (p *runningPromptStub) IsSessionTurnRunning(sessionID string) bool {
	return sessionID == p.running
}

// promptsForSession 只取本测试会话的入队；tick 会扫描共享测试库里所有到期助手，别的测试留下的到期闹钟不算本测试的结果。
func promptsForSession(reqs []app.PromptEnqueueRequest, sid string) []app.PromptEnqueueRequest {
	var out []app.PromptEnqueueRequest
	for _, r := range reqs {
		if r.SessionID == sid {
			out = append(out, r)
		}
	}
	return out
}
