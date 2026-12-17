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

type recordAttach struct {
	promptStub
	store *store.Store
	req   app.SessionAttachRequest
	calls int
}

func (r *recordAttach) AttachSession(ctx context.Context, req app.SessionAttachRequest) (app.SessionAttachResult, error) {
	r.req = req
	r.calls++
	if err := r.store.EnsureSessionOverrideEnv(ctx, req.UserID, req.SessionID); err != nil {
		return app.SessionAttachResult{}, err
	}
	return app.SessionAttachResult{SessionID: req.SessionID, UserID: req.UserID}, nil
}

func TestOpenWorkerCreatesBoundSession(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &recordAttach{store: s}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "task-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "main-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertSessionOverrideEnv(ctx, user, sid, map[string]string{
		kernel.KeyCWD: "bot-" + bot.ID,
	}); err != nil {
		t.Fatal(err)
	}
	taskID := "dream-" + user
	opened, err := m.OpenWorker(ctx, user, sid, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if opened != taskID {
		t.Fatalf("opened=%q", opened)
	}
	if rt.calls != 1 || rt.req.SessionID != taskID || rt.req.Mode != app.SessionAttachRecord {
		t.Fatalf("attach=%+v calls=%d", rt.req, rt.calls)
	}
	if rt.req.Env[kernel.KeySessionKeepalive] != "1" || rt.req.Env[kernel.KeyPromptBaseline] != WorkerBaseline {
		t.Fatalf("env=%v", rt.req.Env)
	}
	got, err := s.SessionBotID(ctx, user, taskID)
	if err != nil || got != bot.ID {
		t.Fatalf("bot=%q err=%v", got, err)
	}
	if _, err := m.OpenWorker(ctx, user, sid, taskID); err != nil {
		t.Fatal(err)
	}
	if rt.calls != 2 || len(rt.req.Env) != 0 {
		t.Fatalf("second attach must keep the existing env: calls=%d env=%v", rt.calls, rt.req.Env)
	}
	if _, err := m.OpenWorker(ctx, user, sid, sid); err == nil {
		t.Fatal("assistant session cannot be the long task")
	}
}
