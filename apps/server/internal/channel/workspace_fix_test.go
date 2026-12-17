package channel

import (
	"context"
	"path/filepath"
	"testing"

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
	id := "rt-localdevice000001"
	if err := desk.RememberClientTerminal(desktop.DeviceInfo{
		DeviceID: id, UserID: user, Hostname: "mbp", OS: "darwin",
		WorkspaceRoot: filepath.Join(root, "ws"),
	}); err != nil {
		t.Fatal(err)
	}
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
