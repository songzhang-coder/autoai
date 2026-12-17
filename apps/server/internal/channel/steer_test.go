package channel

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"autoai/agent/internal/agentloop"
	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/bots"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/runner"
	"autoai/agent/internal/testdb"
)

type recordingSteerProc struct {
	aliveProc
	mu    sync.Mutex
	texts []string
}

func (p *recordingSteerProc) SteerPrompt(text string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.texts = append(p.texts, text)
	return nil
}

func (p *recordingSteerProc) steered() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.texts...)
}

func busyCursorManager(t *testing.T, sid, user string) (*Manager, *recordingSteerProc) {
	t.Helper()
	m := NewManager(store.NewFromDB(testdb.OpenDB(t)), config.Config{AgentsRoot: t.TempDir()})
	m.sessions[sid] = app.SessionAttachResult{SessionID: sid, UserID: user}
	proc := &recordingSteerProc{aliveProc: aliveProc{alive: true}}
	m.backends[sid] = &cursorACPBackend{m: m, sessionID: sid, proc: proc}
	m.activePromptJobs[sid] = "q-running"
	m.promptCancels[sid] = func() {}
	return m, proc
}

// blockUntilCancelStreamer 阻塞到 ctx 取消，用于占住活跃 turn。
type blockUntilCancelStreamer struct{}

func (blockUntilCancelStreamer) Stream(ctx context.Context, _ llm.StreamRequest) (<-chan llm.StreamEvent, error) {
	ch := make(chan llm.StreamEvent)
	go func() {
		defer close(ch)
		<-ctx.Done()
		ch <- llm.StreamEvent{Kind: "text_delta", Text: "cancelled"}
		ch <- llm.StreamEvent{Kind: "stop", StopReason: "end_turn"}
	}()
	return ch, nil
}

func TestHandleSessionMessageSteersActiveLoopTurn(t *testing.T) {
	dir := t.TempDir()
	sid := "sess-steer-ws" + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	sess, err := agentloop.Open(context.Background(), agentloop.OpenOptions{
		SessionID: sid,
		UserID:    "u1",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer:  blockUntilCancelStreamer{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	m := &Manager{
		sessions: map[string]app.SessionAttachResult{
			sid: {SessionID: sid, UserID: "u1"},
		},
		backends:         map[string]sessionBackend{},
		seq:              map[string]int{},
		activePromptJobs: map[string]string{sid: "q-running"},
	}
	m.backends[sid] = &agentLoopBackend{m: m, sessionID: sid, sess: sess}

	done := make(chan error, 1)
	go func() {
		done <- sess.RunTurn(context.Background(), "first", func(agentloop.Event) error { return nil })
	}()

	deadline := time.Now().Add(2 * time.Second)
	for !sess.TurnActive() {
		if time.Now().After(deadline) {
			t.Fatal("turn did not become active")
		}
		time.Sleep(5 * time.Millisecond)
	}

	payload, _ := json.Marshal(map[string]any{"type": "prompt", "text": "改用 bcrypt"})
	if err := m.HandleSessionMessage(context.Background(), sid, app.ChannelWeb, payload); err != nil {
		t.Fatalf("HandleSessionMessage: %v", err)
	}
	if !sess.TurnActive() {
		t.Fatal("steer must not end the turn")
	}

	sess.AbortHard()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunTurn did not return after abort")
	}
}

func TestHandleSessionMessageWaitsForBusyJob(t *testing.T) {
	sid := "sess-wait-busy" + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	m := &Manager{
		sessions: map[string]app.SessionAttachResult{
			sid: {SessionID: sid, UserID: "u1"},
		},
		activePromptJobs: map[string]string{sid: "old"},
		seq:              map[string]int{},
		sessionRuntime:   map[string]sessionTurnRuntime{},
	}
	go func() {
		time.Sleep(40 * time.Millisecond)
		m.endPromptJob(sid, "old")
	}()
	payload, _ := json.Marshal(map[string]any{"type": "prompt", "text": "追加一句"})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := m.HandleSessionMessage(ctx, sid, app.ChannelWeb, payload); err != nil {
		t.Fatalf("HandleSessionMessage: %v", err)
	}
}

func TestHandleSessionMessageSteersActiveCursorPrompt(t *testing.T) {
	sid, user := "sess-steer-cursor"+"-"+strconv.FormatInt(time.Now().UnixNano(), 36), "u-cursor"
	m, proc := busyCursorManager(t, sid, user)
	payload, _ := json.Marshal(map[string]any{"type": "prompt", "text": "改用 bcrypt"})
	if err := m.HandleSessionMessage(context.Background(), sid, app.ChannelWeb, payload); err != nil {
		t.Fatalf("HandleSessionMessage: %v", err)
	}
	if job := m.activePromptJobs[sid]; job != "q-running" {
		t.Fatalf("latch moved: %q", job)
	}
	if got := proc.steered(); len(got) != 1 || got[0] != "改用 bcrypt" {
		t.Fatalf("steered=%v", got)
	}
	events, err := m.store.ListSessionEvents(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range events {
		// 用户气泡按协议 v4 落库为 item.started / item.completed（itemKind=user）。
		if (ev.EventType == "item.started" || ev.EventType == "item.completed" || ev.EventType == "conversation.delta") &&
			strings.Contains(ev.PayloadJSON, `"itemKind": "user"`) && strings.Contains(ev.PayloadJSON, "改用 bcrypt") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("missing user bubble: %+v", events)
	}
}

type recordingLife struct {
	syncN      int
	stageSleep int
	mu         sync.Mutex
	// appendCalls 记下 AppendWake 入参；assistant=true 时真正追加成功。
	appendCalls []struct{ user, sessionID, channel, text string }
	assistant   bool
	// taskReports 记下 ReportTask 入参。
	taskReports []struct{ sessionID, kind string }
	// longTasks 记下 OpenWorker 的本尊会话与 workerId。
	longTasks []string
}

func (l *recordingLife) reported() []struct{ sessionID, kind string } {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]struct{ sessionID, kind string }(nil), l.taskReports...)
}

func (l *recordingLife) Sleep(context.Context, string, string, map[string]any) error {
	return nil
}
func (l *recordingLife) StageSleep(context.Context, string, string, map[string]any) error {
	l.mu.Lock()
	l.stageSleep++
	l.mu.Unlock()
	return nil
}
func (l *recordingLife) CommitSleep(context.Context, string, string) error { return nil }
func (l *recordingLife) ClearStagedSleep(string)                           {}
func (l *recordingLife) Duty(context.Context, string, string, map[string]any) error {
	return nil
}
func (l *recordingLife) Cron(context.Context, string, string, map[string]any) error {
	return nil
}
func (l *recordingLife) EnsureWake(context.Context, string, string) error { return nil }
func (l *recordingLife) AllowWake(context.Context, string, string) error  { return nil }
func (l *recordingLife) AllowTurn(context.Context, string, string) error  { return nil }
func (l *recordingLife) SyncBaseline(context.Context, string, string) error {
	l.syncN++
	return nil
}
func (l *recordingLife) ReportTask(_ context.Context, _, sessionID, kind string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.taskReports = append(l.taskReports, struct{ sessionID, kind string }{sessionID, kind})
	return nil
}
func (l *recordingLife) MaybeCompress(context.Context, string, string, int, string) error {
	return nil
}
func (l *recordingLife) AllowDream(context.Context, string, string) error { return nil }
func (l *recordingLife) NextPark(context.Context, string, string) (time.Time, string, error) {
	return time.Time{}, "", nil
}
func (l *recordingLife) OpenWorker(_ context.Context, _, botSessionID, taskID string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.longTasks = append(l.longTasks, botSessionID+"->"+taskID)
	return taskID, nil
}
func (l *recordingLife) AppendWake(_ context.Context, user, sessionID, channel, text string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.appendCalls = append(l.appendCalls, struct{ user, sessionID, channel, text string }{user, sessionID, channel, text})
	if l.assistant {
		return nil
	}
	return bots.ErrNotAssistantSession
}
func (l *recordingLife) ConsumeScheduled(_ context.Context, _, _, _, promptText, _ string) (string, string, error) {
	return promptText, "", bots.ErrNotAssistantSession
}
func (l *recordingLife) CarryDueWake(_ context.Context, _, _, userText string) (string, error) {
	return userText, bots.ErrNotAssistantSession
}

func (l *recordingLife) appended() []struct{ user, sessionID, channel, text string } {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]struct{ user, sessionID, channel, text string }(nil), l.appendCalls...)
}

func TestStartPromptItemSteersBusyCursor(t *testing.T) {
	sid, user := "sess-steer-busy"+"-"+strconv.FormatInt(time.Now().UnixNano(), 36), "u-busy"
	m, proc := busyCursorManager(t, sid, user)
	life := &recordingLife{}
	m.SetAssistantLife(life)
	runID, err := m.startPromptItem(context.Background(), PromptItem{
		UserID:      user,
		SessionID:   sid,
		ChannelType: app.ChannelWeb,
		Text:        "追加一句",
	})
	if err != nil {
		t.Fatalf("startPromptItem: %v", err)
	}
	if runID != "" {
		t.Fatalf("steer must not open a new run: %q", runID)
	}
	if errors.Is(err, errSessionBusy) {
		t.Fatal("busy cursor prompt must steer")
	}
	if job := m.activePromptJobs[sid]; job != "q-running" {
		t.Fatalf("latch moved: %q", job)
	}
	if got := proc.steered(); len(got) != 1 || got[0] != "追加一句" {
		t.Fatalf("steered=%v", got)
	}
	if life.syncN != 1 {
		t.Fatalf("syncBaseline=%d", life.syncN)
	}
}

func TestStartPromptItemWakeWaitsWhenBusy(t *testing.T) {
	sid, user := "sess-wake-busy"+"-"+strconv.FormatInt(time.Now().UnixNano(), 36), "u-wake"
	m, proc := busyCursorManager(t, sid, user)
	_, err := m.startPromptItem(context.Background(), PromptItem{
		UserID:      user,
		SessionID:   sid,
		ChannelType: "scheduled",
		Text:        "续做 MR !40",
		Beat:        "wake",
	})
	if !errors.Is(err, errSessionBusy) {
		t.Fatalf("err=%v", err)
	}
	if got := proc.steered(); len(got) != 0 {
		t.Fatalf("wake steered=%v", got)
	}
	if m.pendingSteerCount(sid) != 0 {
		t.Fatalf("wake must not enter steer queue")
	}
}

func TestStartPromptItemWakeBusyWithLifeStillBusy(t *testing.T) {
	sid, user := "sess-wake-busy-life"+"-"+strconv.FormatInt(time.Now().UnixNano(), 36), "u-wake-life"
	m, proc := busyCursorManager(t, sid, user)
	life := &recordingLife{}
	m.SetAssistantLife(life)
	runID, err := m.startPromptItem(context.Background(), PromptItem{
		UserID:      user,
		SessionID:   sid,
		ChannelType: "scheduled",
		Text:        "继续岗位职责\n本轮焦点：示例戊：情报 9024",
		Beat:        "wake",
	})
	if !errors.Is(err, errSessionBusy) {
		t.Fatalf("err=%v runID=%q", err, runID)
	}
	if runID != "" {
		t.Fatalf("busy wake must not pretend success: %q", runID)
	}
	if got := proc.steered(); len(got) != 0 {
		t.Fatalf("wake steered=%v", got)
	}
}

func TestStartPromptItemBusyWithoutBackendQueuesSteer(t *testing.T) {
	sid, user := "sess-busy-no-be"+"-"+strconv.FormatInt(time.Now().UnixNano(), 36), "u-no-be"
	m := NewManager(store.NewFromDB(testdb.OpenDB(t)), config.Config{AgentsRoot: t.TempDir()})
	m.sessions[sid] = app.SessionAttachResult{SessionID: sid, UserID: user}
	m.activePromptJobs[sid] = "q-running"
	runID, err := m.startPromptItem(context.Background(), PromptItem{
		UserID:      user,
		SessionID:   sid,
		ChannelType: app.ChannelWeb,
		Text:        "补一句",
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if runID != "" {
		t.Fatalf("must not open run: %q", runID)
	}
	if m.pendingSteerCount(sid) != 1 {
		t.Fatalf("pending=%d", m.pendingSteerCount(sid))
	}
}

func TestStartPromptItemQueuesUntilSteerReady(t *testing.T) {
	sid, user := "sess-steer-queue"+"-"+strconv.FormatInt(time.Now().UnixNano(), 36), "u-queue"
	m := NewManager(store.NewFromDB(testdb.OpenDB(t)), config.Config{AgentsRoot: t.TempDir()})
	m.sessions[sid] = app.SessionAttachResult{SessionID: sid, UserID: user}
	proc := &recordingSteerProc{aliveProc: aliveProc{alive: true}}
	m.backends[sid] = &cursorACPBackend{m: m, sessionID: sid, proc: proc}
	m.activePromptJobs[sid] = "q-running"
	// 未 registerPromptCancel：模拟 CallStream 尚未可 Steer。

	runID, err := m.startPromptItem(context.Background(), PromptItem{
		UserID:      user,
		SessionID:   sid,
		ChannelType: app.ChannelWeb,
		Text:        "我觉得 Playwright 更好",
	})
	if err != nil {
		t.Fatalf("startPromptItem: %v", err)
	}
	if runID != "" {
		t.Fatalf("queued steer must not open a run: %q", runID)
	}
	if m.pendingSteerCount(sid) != 1 {
		t.Fatalf("pending=%d", m.pendingSteerCount(sid))
	}
	if got := proc.steered(); len(got) != 0 {
		t.Fatalf("steered too early: %v", got)
	}

	m.registerPromptCancel(sid, func() {})
	deadline := time.Now().Add(2 * time.Second)
	for m.pendingSteerCount(sid) > 0 || len(proc.steered()) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("queue not drained: pending=%d steered=%v", m.pendingSteerCount(sid), proc.steered())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := proc.steered(); len(got) != 1 || got[0] != "我觉得 Playwright 更好" {
		t.Fatalf("steered=%v", got)
	}
}

func TestSteerQueueFlushesWhenJobEnds(t *testing.T) {
	sid, user := "sess-steer-flush"+"-"+strconv.FormatInt(time.Now().UnixNano(), 36), "u-flush"
	m := NewManager(store.NewFromDB(testdb.OpenDB(t)), config.Config{AgentsRoot: t.TempDir()})
	m.sessions[sid] = app.SessionAttachResult{SessionID: sid, UserID: user}
	m.backends[sid] = &cursorACPBackend{
		m: m, sessionID: sid,
		proc: &recordingSteerProc{aliveProc: aliveProc{alive: true}},
	}
	m.activePromptJobs[sid] = "q-running"

	if _, err := m.startPromptItem(context.Background(), PromptItem{
		UserID: user, SessionID: sid, ChannelType: app.ChannelWeb, Text: "补一句",
	}); err != nil {
		t.Fatal(err)
	}
	if m.pendingSteerCount(sid) != 1 {
		t.Fatalf("pending=%d", m.pendingSteerCount(sid))
	}

	m.endPromptJob(sid, "q-running")
	deadline := time.Now().Add(2 * time.Second)
	for m.pendingSteerCount(sid) > 0 {
		if time.Now().After(deadline) {
			t.Fatal("queue not flushed after job end")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// 队列清空时补发的那一轮仍在后台跑，会往 AgentsRoot 写工作区文件、往库里写状态；
	// 不等它结束，TempDir 清理会因目录非空失败，或 goroutine 撞上已关闭的库。
	waitSteerFlushSettled(t, m, sid)
}

// waitSteerFlushSettled 等到 Steer 泵退出且补发的 prompt 工人结束。
func waitSteerFlushSettled(t *testing.T, m *Manager, sid string) {
	t.Helper()
	sid = NormalizeSessionID(sid)
	deadline := time.Now().Add(5 * time.Second)
	for {
		m.mu.RLock()
		pumping := m.steerPumping[sid]
		pending := len(m.pendingSteers[sid])
		m.mu.RUnlock()
		if !pumping && pending == 0 && !m.sessionHasActivePromptJob(sid) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("flushed steer prompt did not settle: pumping=%v pending=%d", pumping, pending)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestHandleSessionMessageWakeDoesNotSteer(t *testing.T) {
	sid, user := "sess-ws-wake-busy"+"-"+strconv.FormatInt(time.Now().UnixNano(), 36), "u-ws-wake"
	m, proc := busyCursorManager(t, sid, user)
	payload, _ := json.Marshal(map[string]any{"type": "wake", "sessionId": sid, "text": "来自插件"})
	go func() {
		time.Sleep(30 * time.Millisecond)
		m.endPromptJob(sid, "q-running")
	}()
	if err := m.HandleSessionMessage(context.Background(), sid, "plugin-channel", payload); err != nil {
		t.Fatalf("HandleSessionMessage wake: %v", err)
	}
	if got := proc.steered(); len(got) != 0 {
		t.Fatalf("wake steered=%v", got)
	}
	if m.pendingSteerCount(sid) != 0 {
		t.Fatalf("wake must not enter steer queue: pending=%d", m.pendingSteerCount(sid))
	}
}

func TestWakeSessionWaitsNextTurnWhenBusy(t *testing.T) {
	sid, user := "sess-wake-session-busy"+"-"+strconv.FormatInt(time.Now().UnixNano(), 36), "u-wake-session"
	m, proc := busyCursorManager(t, sid, user)
	ctx := context.Background()
	if err := m.store.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	ops := m.sessionOps(sid)
	go func() {
		time.Sleep(30 * time.Millisecond)
		m.endPromptJob(sid, "q-running")
	}()
	out, err := ops.Wake(ctx, user, tools.SessionPromptParams{
		SessionID: sid,
		Text:      "我对待决策事项的决定：选 A",
	})
	if err != nil {
		t.Fatalf("WakeSession: %v", err)
	}
	if runID, _ := out["runId"].(string); runID == "" {
		t.Fatal("wake must open a new run after idle")
	}
	if got := proc.steered(); len(got) != 0 {
		t.Fatalf("WakeSession must not steer: steered=%v", got)
	}
}

func TestWakeSessionIdleAssistantAppendsThenOpens(t *testing.T) {
	sid, user := "sess-wake-idle"+"-"+strconv.FormatInt(time.Now().UnixNano(), 36), "u-wake-idle"
	m, proc := busyCursorManager(t, sid, user)
	m.SetKernel(kernel.New(m.store, m.store, m.DesktopManager(), config.Model{Protocol: "openai", BaseURL: "https://model.test", Model: "m-1", APIKey: "k"}))
	delete(m.activePromptJobs, sid)
	life := &recordingLife{assistant: true}
	m.SetAssistantLife(life)
	ctx := context.Background()
	if err := m.store.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	bot, err := m.store.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	useLocalTerminal(t, m.store, m.DesktopManager(), user, sid)
	// 会话走 Cursor 协议，唤醒沿用测试里的 cursor 后端，不去冷启动常驻本尊。
	if err := m.store.UpsertSessionOverrideEnv(ctx, user, sid, map[string]string{kernel.KeyModelProtocol: "cursor"}); err != nil {
		t.Fatal(err)
	}
	ops := m.sessionOps(sid)
	text := "我对待决策事项的决定：你是示例项目的负责人，负责所有工作"
	out, err := ops.Wake(ctx, user, tools.SessionPromptParams{SessionID: sid, Text: text})
	if err != nil {
		t.Fatalf("WakeSession: %v", err)
	}
	if out["appended"] == true {
		t.Fatalf("idle assistant must open a turn: %+v", out)
	}
	if runID, _ := out["runId"].(string); runID == "" {
		t.Fatalf("idle assistant wake must open a run: %+v", out)
	}
	got := life.appended()
	if len(got) != 1 || got[0].text != text || got[0].channel != "session" {
		t.Fatalf("appendCalls=%+v", got)
	}
	if steered := proc.steered(); len(steered) != 0 {
		t.Fatalf("must not steer: %v", steered)
	}
}

func TestWakeSessionAppendsWhenAssistantBusy(t *testing.T) {
	sid, user := "sess-wake-append-busy"+"-"+strconv.FormatInt(time.Now().UnixNano(), 36), "u-wake-append"
	m, proc := busyCursorManager(t, sid, user)
	life := &recordingLife{assistant: true}
	m.SetAssistantLife(life)
	ctx := context.Background()
	if err := m.store.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	bot, err := m.store.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	ops := m.sessionOps(sid)
	out, err := ops.Wake(ctx, user, tools.SessionPromptParams{
		SessionID: sid,
		Text:      "我对待决策事项的决定：先留着，不出包",
	})
	if err != nil {
		t.Fatalf("WakeSession: %v", err)
	}
	if out["appended"] != true {
		t.Fatalf("busy assistant wake must append: %+v", out)
	}
	if runID, _ := out["runId"].(string); runID != "" {
		t.Fatalf("must not open a run while busy: %q", runID)
	}
	got := life.appended()
	if len(got) != 1 || got[0].text != "我对待决策事项的决定：先留着，不出包" || got[0].channel != "session" {
		t.Fatalf("appendCalls=%+v", got)
	}
	if steered := proc.steered(); len(steered) != 0 {
		t.Fatalf("must not steer: %v", steered)
	}
	if job := m.activePromptJobs[sid]; job != "q-running" {
		t.Fatalf("latch moved: %q", job)
	}
}

func TestPromptSessionSteersWhenBusy(t *testing.T) {
	sid, user := "sess-prompt-session-busy"+"-"+strconv.FormatInt(time.Now().UnixNano(), 36), "u-prompt-session"
	m, proc := busyCursorManager(t, sid, user)
	ctx := context.Background()
	if err := m.store.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	ops := m.sessionOps(sid)
	out, err := ops.Prompt(ctx, user, tools.SessionPromptParams{
		SessionID: sid,
		Text:      "中途纠正一句",
	})
	if err != nil {
		t.Fatalf("PromptSession: %v", err)
	}
	if runID, _ := out["runId"].(string); runID != "" {
		t.Fatalf("busy prompt must steer, got runId=%q", runID)
	}
	if got := proc.steered(); len(got) != 1 || got[0] != "中途纠正一句" {
		t.Fatalf("PromptSession steered=%v", got)
	}
}
