package bots

import (
	"context"
	"strconv"
	"testing"
	"time"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/testdb"
)

type attachStub struct {
	promptStub
	store *store.Store
	n     int
	envN  int
}

func (a *attachStub) BroadcastEnvChanged(string, string, map[string]string) {
	a.envN++
}

func (a *attachStub) AttachSession(ctx context.Context, req app.SessionAttachRequest) (app.SessionAttachResult, error) {
	a.n++
	sid := "sess-" + strconv.Itoa(a.n) + "-" + req.UserID
	if err := a.store.EnsureSessionOverrideEnv(ctx, req.UserID, sid); err != nil {
		return app.SessionAttachResult{}, err
	}
	if len(req.Env) > 0 {
		if err := a.store.UpsertSessionOverrideEnv(ctx, req.UserID, sid, req.Env); err != nil {
			return app.SessionAttachResult{}, err
		}
	}
	return app.SessionAttachResult{SessionID: sid, UserID: req.UserID}, nil
}

func TestEnsureBoundCreatesOneAssistantSession(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &attachStub{store: s}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "bound-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "Lead")
	if err != nil {
		t.Fatal(err)
	}
	bot, err = m.ensureBound(ctx, user, bot)
	if err != nil {
		t.Fatal(err)
	}
	if bot.SessionID == "" {
		t.Fatalf("bot=%+v", bot)
	}
	env, err := s.GetSessionOverrideEnv(ctx, user, bot.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if !kernel.EnvFlag(env, kernel.KeySessionKeepalive) {
		t.Fatalf("keepalive tags=%v", env)
	}
	if env[kernel.KeyCWD] != kernel.AssistantCWD(bot.ID) {
		t.Fatalf("cwd=%q want %q", env[kernel.KeyCWD], kernel.AssistantCWD(bot.ID))
	}
	if env[kernel.KeyPromptBaseline] != assistantBaseline {
		t.Fatalf("baseline=%q", env[kernel.KeyPromptBaseline])
	}
	if err := m.writeDuty(ctx, user, bot.SessionID, "盯盘"); err != nil {
		t.Fatal(err)
	}
	if got := m.readDuty(ctx, user, bot.SessionID); got != "盯盘" {
		t.Fatalf("duty=%q", got)
	}
	wrote := rt.envN
	listed, err := s.QuerySessionSummaries(ctx, user, store.SessionListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range listed {
		if row.SessionID == bot.SessionID {
			t.Fatalf("assistant session listed: %s", row.SessionID)
		}
	}
	again, err := m.ensureBound(ctx, user, bot)
	if err != nil {
		t.Fatal(err)
	}
	if again.SessionID != bot.SessionID || rt.n != 1 {
		t.Fatalf("again=%+v attaches=%d", again, rt.n)
	}
	if rt.envN != wrote {
		t.Fatalf("ensureBound rewrote env broadcasts=%d want=%d", rt.envN, wrote)
	}
}

func TestEnsureBoundWritesCWDWhenKeepaliveAlreadySet(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &attachStub{store: s}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "cwd-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "Lead")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertSessionOverrideEnv(ctx, user, sid, map[string]string{kernel.KeySessionKeepalive: "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	bot, err = s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	bot, err = m.ensureBound(ctx, user, bot)
	if err != nil {
		t.Fatal(err)
	}
	env, err := s.GetSessionOverrideEnv(ctx, user, bot.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if env[kernel.KeyCWD] != kernel.AssistantCWD(bot.ID) {
		t.Fatalf("cwd=%q want %q", env[kernel.KeyCWD], kernel.AssistantCWD(bot.ID))
	}
}

func TestEnsureBoundHealsOrphanRepoCWD(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &attachStub{store: s}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "orphan-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "Lead")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertSessionOverrideEnv(ctx, user, sid, map[string]string{
		kernel.KeySessionKeepalive: "1",
		kernel.KeyCWD:              "demo-app",
		"WS_GIT_REPO":              "",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	bot, err = s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ensureBound(ctx, user, bot); err != nil {
		t.Fatal(err)
	}
	env, err := s.GetSessionOverrideEnv(ctx, user, bot.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if env[kernel.KeyCWD] != kernel.AssistantCWD(bot.ID) {
		t.Fatalf("cwd=%q want %q", env[kernel.KeyCWD], kernel.AssistantCWD(bot.ID))
	}
}

func TestEnsureBoundResetsCWDToBotHome(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &attachStub{store: s}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "repo-cwd-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "Lead")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertSessionOverrideEnv(ctx, user, sid, map[string]string{
		kernel.KeySessionKeepalive: "1",
		kernel.KeyCWD:              "demo-app",
		"WS_GIT_REPO":              "demo-app",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	bot, err = s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ensureBound(ctx, user, bot); err != nil {
		t.Fatal(err)
	}
	env, err := s.GetSessionOverrideEnv(ctx, user, bot.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if env[kernel.KeyCWD] != kernel.AssistantCWD(bot.ID) {
		t.Fatalf("cwd=%q want %q", env[kernel.KeyCWD], kernel.AssistantCWD(bot.ID))
	}
}

func TestCreateBotMakesEach(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &attachStub{store: s}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "mine-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	first, err := m.createBot(ctx, user, "值班", "看盘", "", "", nil, "rt-bound00000000001", "Bound")
	if err != nil {
		t.Fatal(err)
	}
	if first.Title != "值班" || first.SessionID == "" {
		t.Fatalf("first=%+v", first)
	}
	if m.readDuty(ctx, user, first.SessionID) != "看盘" {
		t.Fatalf("duty=%q", m.readDuty(ctx, user, first.SessionID))
	}
	second, err := m.createBot(ctx, user, "巡检", "盯日志", "", "", nil, "rt-bound00000000002", "Bound2")
	if err != nil {
		t.Fatal(err)
	}
	if second.ID == first.ID || second.SessionID == first.SessionID || rt.n != 2 {
		t.Fatalf("second=%+v attaches=%d", second, rt.n)
	}
	if m.readDuty(ctx, user, second.SessionID) != "盯日志" {
		t.Fatalf("second duty=%q", m.readDuty(ctx, user, second.SessionID))
	}
	rows, err := s.ListBots(ctx, user)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
}

func TestBotJSONListsWorkSessions(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "json-" + strconv.FormatInt(time.Now().UnixNano(), 36)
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
	bot, err = s.GetBot(ctx, user, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertSessionOverrideEnv(ctx, user, mainID, map[string]string{
		kernel.KeyPromptSessionRules: "值班",
	}); err != nil {
		t.Fatal(err)
	}
	got := m.botJSON(ctx, bot)
	if got["duty"] != "值班" {
		t.Fatalf("duty=%v", got["duty"])
	}
	tasks, _ := got["tasks"].([]map[string]any)
	if len(tasks) != 1 || tasks[0]["sessionId"] != workID {
		t.Fatalf("tasks=%v", got["tasks"])
	}
}

func TestListedBotsReadsDutyAndTasks(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &attachStub{store: s}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "list-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	first, err := m.createBot(ctx, user, "值班", "看盘", "", "", nil, "rt-bound00000000001", "Bound")
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.createBot(ctx, user, "巡检", "盯日志", "", "", nil, "rt-bound00000000002", "Bound2")
	if err != nil {
		t.Fatal(err)
	}
	workID := "work-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, workID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionBotID(ctx, user, workID, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertSessionWorkStats(ctx, user, workID, store.SessionWorkStats{
		Paths:            []string{"a.go", "b.go"},
		Additions:        12,
		Deletions:        3,
		TotalTokens:      1500,
		ActiveDurationMs: 65000,
	}); err != nil {
		t.Fatal(err)
	}
	items, err := m.listedBots(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items=%d", len(items))
	}
	byID := map[string]map[string]any{}
	for _, item := range items {
		id, _ := item["id"].(string)
		byID[id] = item
	}
	if byID[first.ID]["duty"] != "看盘" || byID[second.ID]["duty"] != "盯日志" {
		t.Fatalf("duty first=%v second=%v", byID[first.ID]["duty"], byID[second.ID]["duty"])
	}
	tasks, _ := byID[first.ID]["tasks"].([]map[string]any)
	if len(tasks) != 1 || tasks[0]["sessionId"] != workID {
		t.Fatalf("first tasks=%v", byID[first.ID]["tasks"])
	}
	if tasks[0]["durationMs"] != 65000 || tasks[0]["totalTokens"] != 1500 ||
		tasks[0]["additions"] != 12 || tasks[0]["deletions"] != 3 || tasks[0]["changedFiles"] != 2 {
		t.Fatalf("stored stats=%v", tasks[0])
	}
	secondTasks, _ := byID[second.ID]["tasks"].([]map[string]any)
	if len(secondTasks) != 0 {
		t.Fatalf("second tasks=%v", secondTasks)
	}
	if rt.n != 2 {
		t.Fatalf("attaches=%d", rt.n)
	}
}
