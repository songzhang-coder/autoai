package auth

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/testdb"
)

func newAuthTestContext(t *testing.T, buf *bytes.Buffer) (*Module, *app.AppContext, *store.Store) {
	t.Helper()
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	if err := st.DeleteWebSession(ctx, "local-dev"); err != nil {
		t.Fatalf("delete local-dev session: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	appCtx := &app.AppContext{Store: st, Logger: logger}
	return NewModule(), appCtx, st
}

func TestInitAutoProvisionsLocalDevSessionWhenEnabled(t *testing.T) {
	var buf bytes.Buffer
	m, appCtx, st := newAuthTestContext(t, &buf)
	t.Setenv("WS_LOCAL_LOGIN", "1")

	if err := m.Init(appCtx); err != nil {
		t.Fatalf("init with WS_LOCAL_LOGIN=1: %v", err)
	}
	rec, ok, err := st.GetWebSession(context.Background(), "local-dev")
	if err != nil {
		t.Fatalf("get local-dev session: %v", err)
	}
	if !ok {
		t.Fatal("local-dev session was not created")
	}
	if rec.UserID != "local" || rec.Provider != "local" {
		t.Fatalf("unexpected local-dev session: %+v", rec)
	}
	if rec.ExpiresAt.Before(time.Now().Add(29 * 24 * time.Hour)) {
		t.Fatalf("local-dev session expiry too soon: %v", rec.ExpiresAt)
	}
	if !strings.Contains(buf.String(), "WS_LOCAL_LOGIN 已启用：仅限本机开发，勿用于生产") {
		t.Fatalf("missing local-login warning: %s", buf.String())
	}

	// Idempotent: a second init refreshes the same token without creating a conflict.
	if err := m.Init(appCtx); err != nil {
		t.Fatalf("second init: %v", err)
	}
	rec2, ok, err := st.GetWebSession(context.Background(), "local-dev")
	if err != nil || !ok {
		t.Fatalf("second get local-dev session: ok=%v err=%v", ok, err)
	}
	if rec2.UserID != "local" || rec2.Token != "local-dev" {
		t.Fatalf("second local-dev session unexpected: %+v", rec2)
	}
}

func TestInitDoesNotProvisionLocalDevSessionWhenDisabled(t *testing.T) {
	var buf bytes.Buffer
	m, appCtx, st := newAuthTestContext(t, &buf)
	t.Setenv("WS_LOCAL_LOGIN", "")

	if err := m.Init(appCtx); err != nil {
		t.Fatalf("init with WS_LOCAL_LOGIN disabled: %v", err)
	}
	if _, ok, err := st.GetWebSession(context.Background(), "local-dev"); err != nil || ok {
		t.Fatalf("local-dev session should not exist when disabled: ok=%v err=%v", ok, err)
	}
	if strings.Contains(buf.String(), "WS_LOCAL_LOGIN 已启用") {
		t.Fatalf("warning should not be logged when disabled: %s", buf.String())
	}
}
