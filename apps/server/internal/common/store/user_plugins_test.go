package store

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"autoai/agent/internal/testdb"
)

func TestListUserPluginsKeepsGoingWhenOneFilesBlobIsBad(t *testing.T) {
	s := NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "plugins-bad-" + strconv.FormatInt(time.Now().UnixNano(), 36)

	okFiles := map[string][]byte{".codex-plugin/plugin.json": []byte(`{"name":"ok"}`)}
	if err := s.PutUserPlugin(ctx, user, UserPlugin{Name: "ok", Version: "1.0.0", Commit: "c1", Files: okFiles}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutUserPlugin(ctx, user, UserPlugin{Name: "broken", Version: "1.0.0", Commit: "c2", Files: okFiles}); err != nil {
		t.Fatal(err)
	}
	// 直接写入非 base64、也非合法 JSON 字符串值的 files，模拟脏数据。
	if _, err := s.exec(ctx, `UPDATE user_plugins SET files = $1::jsonb WHERE owner_user_id = $2 AND name = $3`,
		`{"ui.json": {"nested": true}}`, user, "broken"); err != nil {
		t.Fatal(err)
	}

	rows, err := s.ListUserPlugins(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows=%+v", rows)
	}
	byName := map[string]UserPlugin{}
	for _, row := range rows {
		byName[row.Name] = row
	}
	if byName["ok"].FilesErr != "" || string(byName["ok"].Files[".codex-plugin/plugin.json"]) != `{"name":"ok"}` {
		t.Fatalf("ok=%+v", byName["ok"])
	}
	if byName["broken"].FilesErr == "" || byName["broken"].Files != nil {
		t.Fatalf("broken=%+v", byName["broken"])
	}
}

func TestDecodeUserPluginFilesPlainText(t *testing.T) {
	raw, err := json.Marshal(map[string]string{
		"ui.json":                   "{\n  \"apiVersion\": \"3\"\n}",
		".codex-plugin/plugin.json": `{"name":"llm","version":"2.3.2"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeUserPluginFiles(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	if string(got["ui.json"]) != "{\n  \"apiVersion\": \"3\"\n}" {
		t.Fatalf("ui=%q", got["ui.json"])
	}
	if string(got[".codex-plugin/plugin.json"]) != `{"name":"llm","version":"2.3.2"}` {
		t.Fatalf("manifest=%q", got[".codex-plugin/plugin.json"])
	}
}

func TestUserPlugins(t *testing.T) {
	s := NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "plugins-" + strconv.FormatInt(time.Now().UnixNano(), 36)

	files := map[string][]byte{".codex-plugin/plugin.json": []byte(`{"name":"demo"}`), "assets/logo.png": {0x89, 'P', 'N', 'G', 0}}
	if err := s.PutUserPlugin(ctx, user, UserPlugin{Name: "demo", Version: "1.0.0", Commit: "c1", Files: files}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutUserPlugin(ctx, user, UserPlugin{Name: "alpha", Version: "2.0.0", Commit: "c2", AutoUpdate: true, Files: files}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListUserPlugins(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Name != "alpha" || !rows[0].AutoUpdate || rows[1].Commit != "c1" {
		t.Fatalf("rows=%+v", rows)
	}
	if string(rows[1].Files["assets/logo.png"]) != string(files["assets/logo.png"]) {
		t.Fatal("binary declaration files must round-trip")
	}
	installedAt := rows[1].InstalledAt

	if err := s.PutUserPlugin(ctx, user, UserPlugin{Name: "demo", Version: "1.1.0", Commit: "c3", Files: files}); err != nil {
		t.Fatal(err)
	}
	rows, _ = s.ListUserPlugins(ctx, user)
	if rows[1].Commit != "c3" || rows[1].Version != "1.1.0" || rows[1].InstalledAt != installedAt {
		t.Fatalf("update=%+v (installedAt %s)", rows[1], installedAt)
	}

	if ok, err := s.DeleteUserPlugin(ctx, user, "demo"); err != nil || !ok {
		t.Fatalf("delete ok=%v err=%v", ok, err)
	}
	if ok, err := s.DeleteUserPlugin(ctx, user, "demo"); err != nil || ok {
		t.Fatalf("second delete ok=%v err=%v", ok, err)
	}

	if seeded, err := s.UserPluginsSeeded(ctx, user); err != nil || seeded {
		t.Fatalf("seeded=%v err=%v", seeded, err)
	}
	for range 2 {
		if err := s.MarkUserPluginsSeeded(ctx, user); err != nil {
			t.Fatal(err)
		}
	}
	if seeded, err := s.UserPluginsSeeded(ctx, user); err != nil || !seeded {
		t.Fatalf("seeded=%v err=%v", seeded, err)
	}

	owners, err := s.ListUserPluginOwners(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, id := range owners {
		if id == user {
			found = true
		}
	}
	if !found {
		t.Fatalf("owners=%v", owners)
	}
}
