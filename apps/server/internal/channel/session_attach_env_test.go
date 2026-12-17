package channel

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/testdb"
)

func TestAttachSessionWritesTagsOnCreate(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "attach-tag-user"
	sid := "sess-tag-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	m := NewManager(st, config.Config{})

	got, err := m.AttachSession(ctx, app.SessionAttachRequest{
		UserID:    user,
		SessionID: sid,
		Mode:      app.SessionAttachRecord,
		Env:       kernel.SessionTagPatch(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.SessionID != sid {
		t.Fatalf("id=%s", got.SessionID)
	}
	env, err := st.GetSessionOverrideEnv(ctx, user, sid)
	if err != nil {
		t.Fatal(err)
	}
	if !kernel.EnvFlag(env, kernel.KeySessionKeepalive) {
		t.Fatalf("flags=%v", env)
	}

	again, err := m.AttachSession(ctx, app.SessionAttachRequest{
		UserID:    user,
		SessionID: sid,
		Mode:      app.SessionAttachRecord,
	})
	if err != nil || again.SessionID != sid {
		t.Fatalf("reattach=%+v err=%v", again, err)
	}
}

func TestAttachSessionKeepsConcreteWorkspaceFromEnv(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "attach-ws-user"
	sid := "sess-ws-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	root := t.TempDir()
	m := NewManager(st, config.Config{AgentsRoot: root})
	want := "rt-userpicked0000001"
	if err := m.DesktopManager().RememberClientTerminal(desktop.DeviceInfo{
		DeviceID: want, UserID: user, Hostname: "mbp", OS: "darwin",
		WorkspaceRoot: root,
	}); err != nil {
		t.Fatal(err)
	}

	got, err := m.AttachSession(ctx, app.SessionAttachRequest{
		UserID:    user,
		SessionID: sid,
		Mode:      app.SessionAttachRecord,
		Env: map[string]string{
			kernel.KeyTerminal:      want,
			kernel.KeyTerminalLabel: "本机",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.SessionID != sid {
		t.Fatalf("id=%s", got.SessionID)
	}
	env, err := st.GetSessionOverrideEnv(ctx, user, sid)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(env[kernel.KeyTerminal]) != want {
		t.Fatalf("device=%q want=%q", env[kernel.KeyTerminal], want)
	}
	if strings.TrimSpace(env[kernel.KeyTerminalLabel]) != "本机" {
		t.Fatalf("label=%q", env[kernel.KeyTerminalLabel])
	}
}
