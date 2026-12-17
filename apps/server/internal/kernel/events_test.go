package kernel

import (
	"path/filepath"
	"strings"
	"testing"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/agentloop/plugins/plugintest"
	"autoai/agent/internal/plugincontract"
)

const viewAction = `"open":{"command":{"default":["python3","scripts/a.py"]},"view":"main"}`

// subscriberPlugin 写一个带 actions 与 ui.json on 的插件包并加载。
func subscriberPlugin(t *testing.T, name, actions, on string) (plugins.Package, error) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	plugintest.Write(t, dir, map[string]string{
		".codex-plugin/plugin.json": `{"name":"` + name + `","version":"1.0.0","autoai":{"apiVersion":"3","runtime":{"actions":{` + actions + `}}}}`,
		"ui.json":                   `{"apiVersion":"3","on":[` + on + `]}`,
		"scripts/a.py":              "",
	})
	_, pkg, err := plugintest.Collect(dir)
	return pkg, err
}

func mustSubscriber(t *testing.T, name, actions, on string) plugins.Package {
	t.Helper()
	pkg, err := subscriberPlugin(t, name, actions, on)
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}

func TestSubscribersMatchWhenAndSortByOrder(t *testing.T) {
	editor := mustSubscriber(t, "editor", viewAction, `{"event":"file.open","action":"open","order":10}`)
	office := mustSubscriber(t, "office", viewAction, `{"event":"file.open","action":"open","when":{"file":["*.DOCX","*.pdf"]},"order":5,"title":"Office"}`)
	pkgs := []plugins.Package{editor, office}

	got := SubscribersOf(pkgs, "file.open", map[string]any{"file": "docs/a/report.docx"})
	if len(got) != 2 || got[0].Plugin != "office" || got[1].Plugin != "editor" {
		t.Fatalf("docx subscribers=%+v", got)
	}
	if got[0].View != "main" || got[0].Action != "open" || got[0].Title != "Office" || got[0].Event != "file.open" {
		t.Fatalf("subscriber fields=%+v", got[0])
	}
	if got := SubscribersOf(pkgs, "file.open", map[string]any{"file": "main.go"}); len(got) != 1 || got[0].Plugin != "editor" {
		t.Fatalf("go subscribers=%+v", got)
	}
	if got := SubscribersOf(pkgs, "file.open", map[string]any{"file": 3}); len(got) != 1 {
		t.Fatalf("non-string field only matches subscribers without when: %+v", got)
	}
	if got := SubscribersOf(pkgs, "folder.open", map[string]any{"dir": "a"}); len(got) != 0 {
		t.Fatalf("folder subscribers=%+v", got)
	}
}

func TestWhenRequiresEveryField(t *testing.T) {
	pkg := mustSubscriber(t, "x", viewAction, `{"event":"url.open","action":"open","when":{"url":["https://git.*"],"kind":["mr"]}}`)
	pkgs := []plugins.Package{pkg}
	if got := SubscribersOf(pkgs, "url.open", map[string]any{"url": "https://git.test/a/b", "kind": "mr"}); len(got) != 1 {
		t.Fatalf("all fields hit: %+v", got)
	}
	if got := SubscribersOf(pkgs, "url.open", map[string]any{"url": "https://git.test/a/b"}); len(got) != 0 {
		t.Fatalf("missing field: %+v", got)
	}
	if got := SubscribersOf(pkgs, "url.open", map[string]any{"url": "https://other.test", "kind": "mr"}); len(got) != 0 {
		t.Fatalf("glob miss: %+v", got)
	}
}

func TestCheckSubscriptions(t *testing.T) {
	ok := mustSubscriber(t, "ok", viewAction, `{"event":"file.open","action":"open"}`)
	if err := checkSubscriptions(Plugin{Package: ok}); err != nil {
		t.Fatal(err)
	}
	bad := mustSubscriber(t, "bad", viewAction, `{"event":"file.open","action":"reveal"}`)
	if err := checkSubscriptions(Plugin{Package: bad}); err == nil || !strings.Contains(err.Error(), "未在 runtime.actions 声明") {
		t.Fatalf("err=%v", err)
	}
	if _, err := subscriberPlugin(t, "badname", viewAction, `{"event":"File Open","action":"open"}`); err == nil {
		t.Fatal("event name should fail contract validation")
	}
}

func TestCheckListen(t *testing.T) {
	ok := plugins.Package{Name: "ok"}
	ok.Manifest.AutoAI.Runtime.Listen = "listen"
	ok.Manifest.AutoAI.Runtime.Actions = map[string]plugincontract.RuntimeAction{"listen": {}}
	if err := checkListen(Plugin{Package: ok}); err != nil {
		t.Fatal(err)
	}
	bad := plugins.Package{Name: "bad"}
	bad.Manifest.AutoAI.Runtime.Listen = "listen"
	if err := checkListen(Plugin{Package: bad}); err == nil || !strings.Contains(err.Error(), "未在 runtime.actions 声明") {
		t.Fatalf("err=%v", err)
	}
}
