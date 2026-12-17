package store

import (
	"context"
	"strconv"
	"testing"
	"time"

	"autoai/agent/internal/testdb"
)

func TestInheritLegacyPluginsCopiesUserRowsOntoFirstBot(t *testing.T) {
	s := NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "inherit-legacy-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	files := map[string][]byte{".codex-plugin/plugin.json": []byte(`{"name":"demo"}`)}
	if err := s.PutUserPlugin(ctx, user, UserPlugin{Name: "demo", Version: "1.2.0", Commit: "abc", AutoUpdate: true, Files: files}); err != nil {
		t.Fatal(err)
	}
	if err := s.PatchUserEnv(ctx, user, map[string]any{"DEMO_TOKEN": "secret"}); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkUserPluginsSeeded(ctx, user); err != nil {
		t.Fatal(err)
	}
	first, err := s.InsertBot(ctx, user, "第一")
	if err != nil {
		t.Fatal(err)
	}
	inherited, err := s.InheritLegacyPlugins(ctx, user, first.ID)
	if err != nil || !inherited {
		t.Fatalf("inherit=%v err=%v", inherited, err)
	}
	rows, err := s.ListBotPlugins(ctx, user, first.ID)
	if err != nil || len(rows) != 1 || rows[0].Name != "demo" || rows[0].Commit != "abc" || !rows[0].AutoUpdate {
		t.Fatalf("plugins=%+v err=%v", rows, err)
	}
	env, err := s.GetBotEnv(ctx, user, first.ID)
	if err != nil || env["DEMO_TOKEN"] != "secret" {
		t.Fatalf("env=%v err=%v", env, err)
	}
	seeded, err := s.BotPluginsSeeded(ctx, first.ID)
	if err != nil || !seeded {
		t.Fatalf("seeded=%v err=%v", seeded, err)
	}

	second, err := s.InsertBot(ctx, user, "第二")
	if err != nil {
		t.Fatal(err)
	}
	inherited, err = s.InheritLegacyPlugins(ctx, user, second.ID)
	if err != nil || inherited {
		t.Fatalf("second inherit=%v err=%v", inherited, err)
	}
	rows, err = s.ListBotPlugins(ctx, user, second.ID)
	if err != nil || len(rows) != 0 {
		t.Fatalf("second plugins=%+v err=%v", rows, err)
	}
}
