package plugins_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/agentloop/plugins/plugintest"
)

func TestLoadReadsInterfaceLogo(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{
		"name":"im",
		"version":"2.0.0",
		"autoai":{"apiVersion":"3"},
		"interface":{"displayName":"IM","logo":"./assets/logo.png","composerIcon":"./assets/icon.png"}
	}`)
	mustWrite(t, filepath.Join(root, "assets", "logo.png"), "png")
	pkg := plugintest.Load(t, root)
	if pkg.Manifest.DisplayName() != "IM" {
		t.Fatalf("display=%q", pkg.Manifest.DisplayName())
	}
	if pkg.Logo == nil || pkg.Logo.ContentType != "image/png" || string(pkg.Logo.Data) != "png" {
		t.Fatalf("logo=%+v", pkg.Logo)
	}
}

func TestLoadRejectsBadLogo(t *testing.T) {
	for name, logo := range map[string]string{"traversal": "../secret.png", "format": "./assets/logo.icns"} {
		root := t.TempDir()
		mustWrite(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{"name":"demo","version":"1.0.0","autoai":{"apiVersion":"3"},"interface":{"logo":"`+logo+`"}}`)
		mustWrite(t, filepath.Join(root, "assets", "logo.icns"), "icns")
		if _, _, err := plugintest.Collect(root); err == nil {
			t.Fatalf("%s: want load error", name)
		}
	}
}

func TestLoadHostUIEnvSchema(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{"name":"git","version":"2.0.0","autoai":{"apiVersion":"3"},"interface":{"displayName":"Git"},"skills":"./skills/"}`)
	mustWrite(t, filepath.Join(root, "env.schema.json"), `{"type":"object","title":"Git","x-order":55,"properties":{
		"WS_GIT_REPO":{"type":"string"},
		"GIT_REPOS":{"type":"array"},
		"SSH_PRIVATE_KEY":{"type":"string","x-secret":true}
	}}`)
	mustWrite(t, filepath.Join(root, "ui.json"), `{
		"apiVersion":"3","sessionFields":[{"id":"repo","envKey":"WS_GIT_REPO","action":"selectRepo","content":{"action":"listRepos"}}],
		"commands":[{"id":"git","description":"git cmd"}],
		"env":{"schema":"./env.schema.json"},
		"settings":{"keys":["GIT_REPOS"],"action":"saveSettings"}
	}`)
	_, pkg, err := plugintest.Collect(root)
	if err != nil {
		t.Fatal(err)
	}
	ui := pkg.UI
	if got := strings.Join(ui.EnvKeys, ","); got != "GIT_REPOS,SSH_PRIVATE_KEY,WS_GIT_REPO" {
		t.Fatalf("envKeys=%s", got)
	}
	if ui.EnvProp("SSH_PRIVATE_KEY")["x-secret"] != true || ui.EnvProp("OTHER") != nil {
		t.Fatalf("envProp wrong: %#v", ui.EnvSchema)
	}
	if len(ui.Settings.Keys) != 1 || ui.Settings.Keys[0] != "GIT_REPOS" {
		t.Fatalf("settings=%#v", ui.Settings)
	}
	if len(ui.SessionFields) != 1 || ui.SessionFields[0].EnvKey != "WS_GIT_REPO" {
		t.Fatalf("sessionFields=%#v", ui.SessionFields)
	}
}

func TestLoadHostUIRejectsBadEnvSchema(t *testing.T) {
	for name, c := range map[string]struct{ schema, ui string }{
		"lowercase key":       {`{"properties":{"repos":{"type":"array"}}}`, `{"apiVersion":"3","env":{"schema":"./env.schema.json"}}`},
		"settings undeclared": {`{"properties":{"A_KEY":{"type":"string"}}}`, `{"apiVersion":"3","env":{"schema":"./env.schema.json"},"settings":{"keys":["B_KEY"],"action":"save"}}`},
		"settings no schema":  {``, `{"apiVersion":"3","settings":{"keys":["A_KEY"],"action":"save"}}`},
		"schema escapes":      {``, `{"apiVersion":"3","env":{"schema":"../env.schema.json"}}`},
	} {
		root := t.TempDir()
		mustWrite(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{"name":"demo","version":"1.0.0","autoai":{"apiVersion":"3"}}`)
		if c.schema != "" {
			mustWrite(t, filepath.Join(root, "env.schema.json"), c.schema)
		}
		mustWrite(t, filepath.Join(root, "ui.json"), c.ui)
		if _, _, err := plugintest.Collect(root); err == nil {
			t.Fatalf("%s: want load error", name)
		}
	}
}

func TestLoadHostUISessionFieldsViews(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{"name":"demo","version":"2.0.0","autoai":{"apiVersion":"3"},"interface":{"displayName":"Demo"},"skills":"./skills/"}`)
	mustWrite(t, filepath.Join(root, "ui.json"), `{
		"apiVersion":"3","sessionFields":[{
			"id":"env",
			"title":"环境",
			"order":10,
			"envKey":"DEPLOY_ENV_ID",
			"action":"selectEnv",
			"content":{"action":"listEnvs","items":"items","value":"id","label":"ip"}
		}],
		"views":[{
			"id":"cli",
			"title":"命令行",
			"order":10,
			"content":{"entry":"./ui/cli.html"}
		}]
	}`)
	_, pkg, err := plugintest.Collect(root)
	if err != nil {
		t.Fatal(err)
	}
	ui := pkg.UI
	if len(ui.SessionFields) != 1 || ui.SessionFields[0].EnvKey != "DEPLOY_ENV_ID" {
		t.Fatalf("sessionFields=%#v", ui.SessionFields)
	}
	if len(ui.Views) != 1 || ui.Views[0].Content.Entry != "./ui/cli.html" {
		t.Fatalf("views=%#v", ui.Views)
	}
}

func TestRuntimeActionViewBinding(t *testing.T) {
	write := func(t *testing.T, view string) plugins.Package {
		t.Helper()
		root := t.TempDir()
		mustWrite(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{"name":"files","version":"2.0.0","autoai":{"apiVersion":"3","runtime":{"actions":{"open":{"command":{"default":["bash","./scripts/open.sh"]},"view":"`+view+`"}}}}}`)
		mustWrite(t, filepath.Join(root, "scripts", "open.sh"), "#!/bin/bash\n")
		mustWrite(t, filepath.Join(root, "ui.json"), `{
			"apiVersion":"3",
			"views":[{"id":"editor","title":"文件","content":{"entry":"./ui.json"}}]
		}`)
		_, pkg, err := plugintest.Collect(root)
		if err != nil {
			t.Fatal(err)
		}
		return pkg
	}
	pkg := write(t, "editor")
	if got := pkg.Manifest.AutoAI.Runtime.Actions["open"].View; got != "editor" {
		t.Fatalf("open.view=%q", got)
	}
}

func TestLoadSkillsDir(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{"name":"old","version":"2.0.0","autoai":{"apiVersion":"3"},"skills":"./skills/"}`)
	mustWrite(t, filepath.Join(root, "skills", "old", "SKILL.md"), "---\ndescription: old skill\n---\n# old\n")
	mustWrite(t, filepath.Join(root, "skills", "extra", "SKILL.md"), "# extra\n")
	mustWrite(t, filepath.Join(root, "skills", "extra", "notes.md"), "notes")
	files, pkg, err := plugintest.Collect(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkg.Skills) != 2 || pkg.Skills[0].Name != "extra" || pkg.Skills[1].Dir != "skills/old" {
		t.Fatalf("skills=%+v", pkg.Skills)
	}
	if _, ok := files["skills/extra/notes.md"]; ok {
		t.Fatal("declaration files carry SKILL.md only")
	}
	reloaded, err := plugins.Load(files)
	if err != nil || len(reloaded.Skills) != 2 {
		t.Fatalf("reload skills=%+v err=%v", reloaded.Skills, err)
	}
}

func TestLoadHostUIInvalidJSON(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{"name":"demo","version":"2.0.0","autoai":{"apiVersion":"3"}}`)
	mustWrite(t, filepath.Join(root, "ui.json"), `{"sessionFields":[{"id":"envs",}]}`)
	if _, _, err := plugintest.Collect(root); err == nil {
		t.Fatal("expected ui.json parse error")
	}
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
