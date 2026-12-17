package channel

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/testdb"
)

func TestResolveSessionWorkspaceKeepsLocalTerminal(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	root := t.TempDir()
	m := NewManager(st, config.Config{AgentsRoot: root})
	desk := m.DesktopManager()

	user := "u-keep-local"
	id := "rt-10ca1de71ce00001"
	claimClientTerminal(t, desk, user, id, "mbp", "darwin", filepath.Join(root, "ws"))
	got, err := m.resolveSessionWorkspaceDevice(context.Background(), user, id)
	if err != nil {
		t.Fatal(err)
	}
	if got != id {
		t.Fatalf("got %q want %q", got, id)
	}
}

func TestFixSessionWorkspaceRewritesMissingTerminal(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	root := t.TempDir()
	m := NewManager(st, config.Config{AgentsRoot: root})

	ctx := context.Background()
	user := "u-fix-missing"
	sid := "sess-missing-1"
	gone := "rt-missingdevice0001"
	if err := st.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertSessionOverrideEnv(ctx, user, sid, map[string]string{
		desktop.EnvWorkspaceDevice: gone,
	}); err != nil {
		t.Fatal(err)
	}

	// 无 docker 时 EnsurePlatformDesktop 会失败；至少要走进换绑路径而不是 terminal not found。
	err := m.FixSessionWorkspace(ctx, user, sid)
	if err == nil {
		t.Fatal("expected ensure ubuntu to fail without docker runtime")
	}
	if desktop.IsTerminalNotFound(err) {
		t.Fatalf("should rematerialize, not terminal not found: %v", err)
	}
}

func TestAttachSessionNoDockerFallsBackToOnlineLocalTerminal(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	root := t.TempDir()
	m := NewManager(st, config.Config{AgentsRoot: root})
	desk := m.DesktopManager()
	ctx := context.Background()
	user := "u-nodocker-local"
	id := "rt-10ca1de71ce00003"
	claimClientTerminal(t, desk, user, id, "box", "linux", filepath.Join(root, "ws"))
	desk.Devices().Upsert(desktop.DeviceInfo{
		DeviceID: id, UserID: user, Kind: desktop.DeviceKindClient, OS: "linux",
		WorkspaceRoot: filepath.Join(root, "ws"),
		Capabilities:  []string{"exec", "fs", "pty"},
	}, func(any) error { return nil })

	res, err := m.AttachSession(ctx, app.SessionAttachRequest{UserID: user, Mode: app.SessionAttachRecord})
	if err != nil {
		t.Fatalf("attach with online local terminal: %v", err)
	}
	env, err := st.GetSessionOverrideEnv(ctx, user, res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if got := env[desktop.EnvWorkspaceDevice]; got != id {
		t.Fatalf("workspace device=%q want local %q", got, id)
	}
	if _, err := desk.Ensure(ctx, user, id); err != nil {
		t.Fatalf("open bound local terminal: %v", err)
	}
}

func TestAttachSessionNoDockerWithoutTerminalLeavesNoSession(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	m := NewManager(st, config.Config{AgentsRoot: t.TempDir()})
	ctx := context.Background()
	user := "u-nodocker-none"
	sid := "sess-nodocker-none-1"
	if _, err := m.AttachSession(ctx, app.SessionAttachRequest{UserID: user, SessionID: sid, Mode: app.SessionAttachRecord}); err == nil {
		t.Fatal("expected attach to fail without docker and without a local terminal")
	}
	if _, err := st.ResolveSessionOwnerUser(ctx, sid); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("failed create must not leave a session row")
	}
}
