package kernel

import (
	"context"
	"os"
	"strings"
	"testing"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/testdb"
)

const (
	commitA = "1111111111111111111111111111111111111111"
	commitB = "2222222222222222222222222222222222222222"
)

// fakeTerminals 终端目录：按终端 id 给出系统与工作空间根。
type fakeTerminals map[string]desktop.TerminalPlace

func (f fakeTerminals) TerminalPlace(_, terminal string) (desktop.TerminalPlace, error) {
	if p, ok := f[terminal]; ok {
		return p, nil
	}
	return desktop.TerminalPlace{}, os.ErrNotExist
}

var testTerminals = fakeTerminals{
	"term-linux": {OS: "linux", WorkspaceRoot: "/home/autoai"},
	"win-01":     {OS: "windows", WorkspaceRoot: `C:\Users\carol\autoai`},
}

// manifestFiles 只有清单的声明文件；autoaiExtra 拼进 autoai 段。
func manifestFiles(name, autoaiExtra string) plugins.Files {
	return plugins.Files{plugins.ManifestRelPath: []byte(`{"name":"` + name + `","version":"1.0.0","autoai":{"apiVersion":"3"` + autoaiExtra + `}}`)}
}

// testBot 每个用例一个 bot id：bot_env / bot_plugins 以 (bot_id, …) 为主键，
// 共享测试库里多个用户复用同一个 bot id 会互相覆盖。
func testBotID(t *testing.T) string {
	return "bot-" + strings.ReplaceAll(t.Name(), "/", "-")
}

func putPlugin(t *testing.T, st *store.Store, user, botID, name, commit string, files plugins.Files) {
	t.Helper()
	if err := st.PutBotPlugin(context.Background(), user, botID, store.UserPlugin{Name: name, Version: "1.0.0", Commit: commit, Files: files}); err != nil {
		t.Fatal(err)
	}
}

func resolveKernel(t *testing.T) (*Kernel, *store.Store) {
	t.Helper()
	st := store.NewFromDB(testdb.OpenDB(t))
	return New(st, st, testTerminals, config.Model{}), st
}

func errorFor(b Bundle, plugin string) string {
	for _, e := range b.Errors {
		if e.Plugin == plugin {
			return e.Err
		}
	}
	return ""
}

func TestResolveReadsInstalledRowsAndReportsErrors(t *testing.T) {
	k, st := resolveKernel(t)
	testBot := testBotID(t)
	user := "kernel-resolve-" + t.Name()
	putPlugin(t, st, user, testBot, "alpha", commitA, manifestFiles("alpha", ""))
	putPlugin(t, st, user, testBot, "beta", commitB, manifestFiles("beta", ""))
	putPlugin(t, st, user, testBot, "renamed", commitA, manifestFiles("other", ""))
	badUI := manifestFiles("badui", "")
	badUI[plugins.UIRelPath] = []byte(`{"apiVersion":"3","unknownKey":true}`)
	putPlugin(t, st, user, testBot, "badui", commitA, badUI)
	putPlugin(t, st, user, testBot, "winonly", commitA, manifestFiles("winonly", `,"platforms":["windows"]`))

	b, err := k.Resolve(context.Background(), user, testBot, "term-linux")
	if err != nil {
		t.Fatal(err)
	}
	if b.Terminal != (Terminal{ID: "term-linux", OS: "linux", Workspace: "/home/autoai"}) || b.ID == "" {
		t.Fatalf("bundle header=%+v", b)
	}
	want := map[string]string{"alpha": commitA, "beta": commitB}
	if len(b.Plugins) != len(want) {
		t.Fatalf("plugins=%+v errors=%+v", b.Plugins, b.Errors)
	}
	for _, p := range b.Plugins {
		if want[p.Name()] != p.Commit {
			t.Fatalf("%s commit=%q want %q", p.Name(), p.Commit, want[p.Name()])
		}
	}
	for _, plugin := range []string{"renamed", "badui", "winonly"} {
		if errorFor(b, plugin) == "" {
			t.Fatalf("%s should be reported in Errors: %+v", plugin, b.Errors)
		}
	}
	if p, err := b.Find("alpha"); err != nil || p.Commit != commitA {
		t.Fatalf("Find alpha=%+v err=%v", p, err)
	}
	if got := b.Terminal.Path(b.Plugins[0].Dir()); got != "/home/autoai/autoai-plugins/"+testBot+"/alpha" {
		t.Fatalf("plugin path=%s", got)
	}
}

func TestResolveReportsCorruptFilesWithoutBlockingOthers(t *testing.T) {
	k, st := resolveKernel(t)
	testBot := testBotID(t)
	user := "kernel-resolve-" + t.Name()
	putPlugin(t, st, user, testBot, "alpha", commitA, manifestFiles("alpha", ""))
	putPlugin(t, st, user, testBot, "broken", commitB, manifestFiles("broken", ""))
	if err := st.Exec(context.Background(),
		`UPDATE bot_plugins SET files = $1::jsonb WHERE owner_user_id = $2 AND bot_id = $3 AND name = $4`,
		`{"ui.json": {"nested": true}}`, user, testBot, "broken"); err != nil {
		t.Fatal(err)
	}

	b, err := k.Resolve(context.Background(), user, testBot, "term-linux")
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Plugins) != 1 || b.Plugins[0].Name() != "alpha" {
		t.Fatalf("plugins=%+v errors=%+v", b.Plugins, b.Errors)
	}
	msg := errorFor(b, "broken")
	if msg == "" || !strings.Contains(msg, "声明文件") {
		t.Fatalf("broken error=%q errors=%+v", msg, b.Errors)
	}
}

func TestResolveBundleIDFollowsCommit(t *testing.T) {
	k, st := resolveKernel(t)
	testBot := testBotID(t)
	user := "kernel-resolve-" + t.Name()
	putPlugin(t, st, user, testBot, "demo", commitA, manifestFiles("demo", ""))

	first, err := k.Resolve(context.Background(), user, testBot, "term-linux")
	if err != nil {
		t.Fatal(err)
	}
	again, err := k.Resolve(context.Background(), user, testBot, "term-linux")
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != again.ID {
		t.Fatalf("same commits must give same id: %s vs %s", first.ID, again.ID)
	}
	putPlugin(t, st, user, testBot, "demo", commitB, manifestFiles("demo", ""))
	updated, err := k.Resolve(context.Background(), user, testBot, "term-linux")
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID == first.ID {
		t.Fatal("new commit must change bundle id")
	}
}

func TestResolveClientTerminalUsesItsPlace(t *testing.T) {
	k, st := resolveKernel(t)
	testBot := testBotID(t)
	user := "kernel-resolve-" + t.Name()
	putPlugin(t, st, user, testBot, "both", commitA, manifestFiles("both", `,"platforms":["windows","linux"]`))
	putPlugin(t, st, user, testBot, "linuxonly", commitB, manifestFiles("linuxonly", `,"platforms":["linux"]`))

	b, err := k.Resolve(context.Background(), user, testBot, "win-01")
	if err != nil {
		t.Fatal(err)
	}
	if b.Terminal.OS != "windows" || b.Terminal.ID != "win-01" {
		t.Fatalf("terminal=%+v", b.Terminal)
	}
	if len(b.Plugins) != 1 || b.Plugins[0].Name() != "both" {
		t.Fatalf("plugins=%+v errors=%+v", b.Plugins, b.Errors)
	}
	if got := b.Terminal.Path(b.Plugins[0].Dir()); got != `C:\Users\carol\autoai\autoai-plugins\`+testBot+`\both` {
		t.Fatalf("plugin path=%s", got)
	}
	if !strings.Contains(errorFor(b, "linuxonly"), "windows") {
		t.Fatalf("linuxonly error=%q", errorFor(b, "linuxonly"))
	}
}

func TestResolveUnknownTerminalFails(t *testing.T) {
	testBot := testBotID(t)
	k := New(nil, nil, testTerminals, config.Model{})
	if _, err := k.Resolve(context.Background(), "dave", testBot, "mac-01"); err == nil {
		t.Fatal("unknown terminal must fail resolution")
	}
}

func TestResolveRequiresUserAndTerminal(t *testing.T) {
	testBot := testBotID(t)
	k := New(nil, nil, testTerminals, config.Model{})
	for _, c := range [][2]string{{"", ""}, {"erin", ""}} {
		if _, err := k.Resolve(context.Background(), c[0], testBot, c[1]); err == nil {
			t.Fatalf("Resolve(%q,%q) must fail", c[0], c[1])
		}
	}
}
