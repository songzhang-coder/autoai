package plugins_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/agentloop/plugins/plugintest"
)

func TestCollectRequiresAutoAI(t *testing.T) {
	root := t.TempDir()
	mustWriteRaw(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{"name":"demo","version":"1.0.0"}`)
	_, _, err := plugintest.Collect(root)
	if err == nil || !strings.Contains(err.Error(), "'autoai'") {
		t.Fatalf("error=%v", err)
	}
	mustWriteRaw(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{"name":"demo","version":"1.0.0","autoai":{"apiVersion":"2"}}`)
	if _, _, err := plugintest.Collect(root); err == nil || !strings.Contains(err.Error(), "apiVersion") {
		t.Fatalf("error=%v", err)
	}
}

func TestCollectRejectsMissingCommandFile(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "scripts", "open.py"), "")
	mustWrite(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{"name":"demo","version":"2.0.0",
		"autoai":{"apiVersion":"3","runtime":{"actions":{"open":{"command":{"default":["python3","scripts/open.py"],"windows":["python","scripts/gone.py"]}}}}}}`)
	_, _, err := plugintest.Collect(root)
	if err == nil || !strings.Contains(err.Error(), "command.windows: scripts/gone.py") {
		t.Fatalf("error=%v", err)
	}
}

func mustWriteRaw(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOfficialPluginsValidate(t *testing.T) {
	roots, err := filepath.Glob(filepath.Join(plugintest.ClonesDir(t), "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range roots {
		if _, err := os.Stat(filepath.Join(root, plugins.ManifestRelPath)); err != nil {
			continue
		}
		t.Run(filepath.Base(root), func(t *testing.T) {
			if _, _, err := plugintest.Collect(root); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCollectOptionalUsageDoc(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{"name":"demo","version":"2.0.0","autoai":{"apiVersion":"3"}}`)
	mustWrite(t, filepath.Join(root, "README.md"), "# ignore\n")
	mustWrite(t, filepath.Join(root, "docs", "usage.md"), "# Demo\n\n用法说明。\n")
	files, pkg, err := plugintest.Collect(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["README.md"]; ok {
		t.Fatal("README.md must stay out of declaration files")
	}
	raw, ok := files[plugins.UsageRelPath]
	if !ok || !strings.Contains(string(raw), "用法说明") {
		t.Fatalf("usage=%q ok=%v", raw, ok)
	}
	if !strings.Contains(pkg.UsageMarkdown, "用法说明") {
		t.Fatalf("UsageMarkdown=%q", pkg.UsageMarkdown)
	}
	reloaded, err := plugins.Load(files)
	if err != nil || !strings.Contains(reloaded.UsageMarkdown, "用法说明") {
		t.Fatalf("reload UsageMarkdown=%q err=%v", reloaded.UsageMarkdown, err)
	}
}

func TestCollectRejectsAgentActionField(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{
		"name":"demo","version":"2.0.0",
		"autoai":{"apiVersion":"3","runtime":{"actions":{"probe":{"command":{"default":["bash","./scripts/probe.sh"]},"agent":true,"description":"Probe"}}}}
	}`)
	mustWrite(t, filepath.Join(root, "scripts", "probe.sh"), "#!/bin/sh\n")
	if _, _, err := plugintest.Collect(root); err == nil {
		t.Fatal("actions are reached through events; the agent field must fail contract validation")
	}
}
