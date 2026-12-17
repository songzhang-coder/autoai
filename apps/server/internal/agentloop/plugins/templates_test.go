package plugins_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"autoai/agent/internal/agentloop/plugins/platformplugin"
	"autoai/agent/internal/agentloop/plugins/plugintest"
)

// templateFiles 平台内置技能 templates/ 到新插件目录的对应关系。
var templateFiles = map[string]string{
	"plugin.json.tmpl":     ".codex-plugin/plugin.json",
	"ui.json.tmpl":         "ui.json",
	"env.schema.json.tmpl": "env.schema.json",
	"mcp.json.tmpl":        ".mcp.json",
	"SKILL.md.tmpl":        "skills/{{NAME}}/SKILL.md",
	"usage.md.tmpl":        "docs/usage.md",
	"ui-page.html.tmpl":    "ui/page.html",
	"plugin-sdk.js":        "ui/plugin-sdk.js",
	"autoai_action.py":     "scripts/autoai_action.py",
	"list_items.py.tmpl":   "scripts/list_items.py",
	"select_item.py.tmpl":  "scripts/select_item.py",
	"run.py.tmpl":          "scripts/run.py",
	"save_settings.py":     "scripts/save_settings.py",
	"save_settings.sh":     "scripts/save_settings.sh",
	"json.sh":              "scripts/json.sh",
}

func renderTemplatePlugin(t *testing.T) string {
	t.Helper()
	vars := strings.NewReplacer(
		"{{NAME}}", "demo",
		"{{PREFIX}}", "DEMO",
		"{{DISPLAY_NAME}}", "演示",
		"{{DESCRIPTION}}", "模板生成的演示插件",
		"{{VERSION}}", "0.1.0",
	)
	root := t.TempDir()
	seen := map[string]bool{}
	err := platformplugin.WalkSkillFiles(func(rel string, data []byte) error {
		if !strings.HasPrefix(rel, "templates/") {
			return nil
		}
		name := strings.TrimPrefix(rel, "templates/")
		if strings.Contains(name, "/") {
			// plugin-sdk 子目录等：按相对路径写出
			dest := filepath.Join(root, "ui", "src", filepath.FromSlash(name))
			if strings.HasPrefix(name, "plugin-sdk/") {
				dest = filepath.Join(root, "ui", "src", filepath.FromSlash(name))
				mustWriteRaw(t, dest, vars.Replace(string(data)))
				return nil
			}
			return nil
		}
		to, ok := templateFiles[name]
		if !ok {
			t.Errorf("templates/%s is not mapped", name)
			return nil
		}
		seen[name] = true
		mustWriteRaw(t, filepath.Join(root, filepath.FromSlash(vars.Replace(to))), vars.Replace(string(data)))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name := range templateFiles {
		if !seen[name] {
			t.Errorf("missing template %s", name)
		}
	}
	return root
}

// TestPluginTemplatesBuildValidPlugin 按技能里的对应表铺开模板，得到的插件通过契约校验。
func TestPluginTemplatesBuildValidPlugin(t *testing.T) {
	root := renderTemplatePlugin(t)
	manifest := filepath.Join(root, ".codex-plugin", "plugin.json")
	raw, _ := os.ReadFile(manifest)
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["mcpServers"] = "./.mcp.json"
	raw, _ = json.Marshal(doc)
	mustWriteRaw(t, manifest, string(raw))

	pkg := plugintest.Load(t, root)
	if len(pkg.UI.On) != 1 || pkg.UI.On[0].Event != "demo.run" || pkg.UI.On[0].Action != "run" {
		t.Fatalf("subscriptions=%+v", pkg.UI.On)
	}
	if len(pkg.Skills) != 1 || pkg.Skills[0].Name != "demo" {
		t.Fatalf("skills=%+v", pkg.Skills)
	}
	if got := strings.Join(pkg.UI.EnvKeys, ","); got != "DEMO_ITEM,DEMO_TOKEN" {
		t.Fatalf("env keys=%s", got)
	}
}

// TestPluginTemplateScriptsSpeakActionProtocol 模板脚本按动作协议读请求、写信封。
func TestPluginTemplateScriptsSpeakActionProtocol(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	root := renderTemplatePlugin(t)
	cases := []struct {
		script, input, want string
		env                 map[string]string
	}{
		{"list_items.py", `{}`, `"items":`, map[string]string{"DEMO_TOKEN": "t"}},
		{"list_items.py", `{}`, `先在插件设置里填写 Token`, map[string]string{}},
		{"select_item.py", `{"value":"alpha"}`, `"envPatch": {"session": {"DEMO_ITEM": "alpha"}}`, map[string]string{}},
		{"run.py", `{"query":"q"}`, `"item": "alpha"`, map[string]string{"DEMO_ITEM": "alpha"}},
		{"save_settings.py", `{"values":{"DEMO_TOKEN":"t"}}`, `"envPatch": {"user": {"DEMO_TOKEN": "t"}}`, map[string]string{}},
	}
	for _, c := range cases {
		var input map[string]any
		_ = json.Unmarshal([]byte(c.input), &input)
		req, _ := json.Marshal(map[string]any{
			"v": 1, "action": c.script, "input": input, "env": c.env,
			"session":  map[string]any{"id": "s", "cwd": root, "workspace": root},
			"terminal": map[string]any{"id": "docker", "os": "linux"},
		})
		cmd := exec.Command(python, filepath.Join("scripts", c.script))
		cmd.Dir = root
		cmd.Stdin = strings.NewReader(string(req) + "\n")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", c.script, err)
		}
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		envelope := lines[len(lines)-1]
		if !strings.Contains(envelope, c.want) {
			t.Fatalf("%s input=%s: envelope %s lacks %s", c.script, c.input, envelope, c.want)
		}
	}
}
