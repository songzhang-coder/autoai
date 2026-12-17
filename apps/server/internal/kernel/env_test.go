package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"autoai/agent/internal/agentloop/mcp"
	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/agentloop/plugins/plugintest"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/plugincontract"
	"autoai/agent/internal/testdb"
)

// TestReservedKeysMatchContract 平台保留键与契约 ReservedEnvKey 枚举逐项一致。
func TestReservedKeysMatchContract(t *testing.T) {
	var doc struct {
		Defs map[string]struct {
			Enum []string `json:"enum"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(plugincontract.SchemaJSON, &doc); err != nil {
		t.Fatal(err)
	}
	want := doc.Defs["ReservedEnvKey"].Enum
	var got []string
	for key := range ReservedKeys {
		got = append(got, key)
	}
	sort.Strings(want)
	sort.Strings(got)
	if len(want) == 0 || strings.Join(want, ",") != strings.Join(got, ",") {
		t.Fatalf("contract=%v kernel=%v", want, got)
	}
}

func TestEnvFlag(t *testing.T) {
	for _, v := range []string{"1", "true", "TRUE", "yes", "Yes"} {
		if !EnvFlag(map[string]string{"K": v}, "K") {
			t.Fatalf("%q should be on", v)
		}
	}
	for _, v := range []string{"", "0", "false", "no"} {
		if EnvFlag(map[string]string{"K": v}, "K") {
			t.Fatalf("%q should be off", v)
		}
	}
}

func TestSessionTagPatchAndFields(t *testing.T) {
	patch := SessionTagPatch(true)
	if patch[KeySessionKeepalive] != "1" {
		t.Fatalf("patch=%v", patch)
	}
	fields := SessionTagFields(patch)
	if fields["keepalive"] != true {
		t.Fatalf("fields=%v", fields)
	}
	empty := SessionTagPatch(false)
	if len(empty) != 0 {
		t.Fatalf("empty=%v", empty)
	}
}

func TestComposerSelectionPatchSkipsPromptAndKeepalive(t *testing.T) {
	got := ComposerSelectionPatch(map[string]string{
		KeyCWD:                    "bot-main",
		KeyTerminal:               "dev-1",
		KeyTerminalLabel:          "Dev",
		KeyModel:                  "m-1",
		KeyModelProtocol:          "openai",
		KeySessionKeepalive:       "1",
		KeyPromptBaseline:         "assistant baseline",
		KeyPromptSessionRules:     "duty",
		KeyMemory:                 "/home/autoai/.autoai/bots/x/MEMORY.md",
		KeySubtaskModelProviderID: "sub-provider",
		KeySubtaskModelProviderRR: "3",
		"REPO":                    "auto_a",
		"EMPTY":                   "  ",
	})
	want := map[string]string{
		KeyCWD:           "bot-main",
		KeyTerminal:      "dev-1",
		KeyTerminalLabel: "Dev",
		KeyModel:         "m-1",
		KeyModelProtocol: "openai",
		"REPO":           "auto_a",
	}
	if len(got) != len(want) {
		t.Fatalf("got=%v want=%v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("key %s: got=%q want=%q full=%v", k, got[k], v, got)
		}
	}
	if _, ok := got[KeySubtaskModelProviderID]; ok {
		t.Fatalf("subtask provider leaked: %v", got)
	}
	if _, ok := got[KeySubtaskModelProviderRR]; ok {
		t.Fatalf("subtask rr leaked: %v", got)
	}
}

func TestParseAndFormatSubtaskModelProviderIDs(t *testing.T) {
	if got := ParseSubtaskModelProviderIDs("a, b, a"); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("comma=%v", got)
	}
	if got := ParseSubtaskModelProviderIDs(`["x","y","x"]`); len(got) != 2 || got[0] != "x" || got[1] != "y" {
		t.Fatalf("json=%v", got)
	}
	if FormatSubtaskModelProviderIDs(nil) != "" {
		t.Fatal("empty format")
	}
	if FormatSubtaskModelProviderIDs([]string{"only"}) != "only" {
		t.Fatalf("single=%q", FormatSubtaskModelProviderIDs([]string{"only"}))
	}
	if FormatSubtaskModelProviderIDs([]string{"a", "b"}) != `["a","b"]` {
		t.Fatalf("multi=%q", FormatSubtaskModelProviderIDs([]string{"a", "b"}))
	}
}

func TestNextSubtaskModelProviderRoundRobin(t *testing.T) {
	ids := []string{"a", "b", "c"}
	got, next := NextSubtaskModelProvider(ids, "0")
	if got != "a" || next != "1" {
		t.Fatalf("0 -> %q %q", got, next)
	}
	got, next = NextSubtaskModelProvider(ids, "1")
	if got != "b" || next != "2" {
		t.Fatalf("1 -> %q %q", got, next)
	}
	got, next = NextSubtaskModelProvider(ids, "5")
	if got != "c" || next != "6" {
		t.Fatalf("5 -> %q %q", got, next)
	}
}

func TestLongTaskEnvFromBotInheritsSelections(t *testing.T) {
	got, patch := LongTaskEnvFromBot(map[string]string{
		KeyTerminal:           "dev-1",
		KeyModel:              "m-1",
		KeyModelProviderID:    "main-provider",
		KeyPromptSessionRules: "duty",
		KeySessionKeepalive:   "0",
	}, "bot-42")
	if got[KeySessionKeepalive] != "1" {
		t.Fatalf("keepalive=%v", got)
	}
	if got[KeyTerminal] != "dev-1" || got[KeyModel] != "m-1" {
		t.Fatalf("selections=%v", got)
	}
	if got[KeyModelProviderID] != "main-provider" {
		t.Fatalf("provider=%q", got[KeyModelProviderID])
	}
	if _, ok := got[KeyPromptSessionRules]; ok {
		t.Fatalf("prompt leaked: %v", got)
	}
	if got[KeyCWD] != AssistantCWD("bot-42") {
		t.Fatalf("cwd=%q", got[KeyCWD])
	}
	if len(patch) != 0 {
		t.Fatalf("patch=%v", patch)
	}
}

func TestLongTaskEnvFromBotUsesSubtaskProvider(t *testing.T) {
	got, patch := LongTaskEnvFromBot(map[string]string{
		KeyModelProviderID:        "main-provider",
		KeyModel:                  "main-model",
		KeyModelProtocol:          "openai",
		KeyModelBaseURL:           "https://main.example",
		KeyModelAPIKey:            "main-key",
		KeyModelAuthToken:         "main-token",
		KeySubtaskModelProviderID: "sub-provider",
		KeyTerminal:               "dev-1",
	}, "bot-42")
	if got[KeyModelProviderID] != "sub-provider" {
		t.Fatalf("provider=%q", got[KeyModelProviderID])
	}
	if got[KeyModel] != "" || got[KeyModelProtocol] != "" || got[KeyModelBaseURL] != "" ||
		got[KeyModelAPIKey] != "" || got[KeyModelAuthToken] != "" || got[KeyContextWindow] != "" {
		t.Fatalf("resolved model keys should clear for syncModel: %v", got)
	}
	if _, ok := got[KeySubtaskModelProviderID]; ok {
		t.Fatalf("subtask key leaked: %v", got)
	}
	if got[KeyTerminal] != "dev-1" {
		t.Fatalf("terminal=%q", got[KeyTerminal])
	}
	if patch[KeySubtaskModelProviderRR] != "1" {
		t.Fatalf("rr patch=%v", patch)
	}
}

func TestLongTaskEnvFromBotRoundRobinsPool(t *testing.T) {
	parent := map[string]string{
		KeyModelProviderID:        "main",
		KeySubtaskModelProviderID: `["a","b"]`,
		KeySubtaskModelProviderRR: "1",
	}
	got, patch := LongTaskEnvFromBot(parent, "bot-1")
	if got[KeyModelProviderID] != "b" {
		t.Fatalf("provider=%q", got[KeyModelProviderID])
	}
	if patch[KeySubtaskModelProviderRR] != "2" {
		t.Fatalf("rr=%v", patch)
	}
	parent[KeySubtaskModelProviderRR] = patch[KeySubtaskModelProviderRR]
	got, patch = LongTaskEnvFromBot(parent, "bot-1")
	if got[KeyModelProviderID] != "a" {
		t.Fatalf("wrap provider=%q", got[KeyModelProviderID])
	}
	if patch[KeySubtaskModelProviderRR] != "3" {
		t.Fatalf("wrap rr=%v", patch)
	}
}

func TestLongTaskEnvFromBotKeepsParentCWD(t *testing.T) {
	got, _ := LongTaskEnvFromBot(map[string]string{KeyCWD: "shared-work"}, "bot-42")
	if got[KeyCWD] != "shared-work" {
		t.Fatalf("cwd=%q", got[KeyCWD])
	}
}

// statePlugin 在临时目录写一个插件包并加载；props 非空时写 env.schema.json（properties 即 props）并在 ui.json 引用。
func statePlugin(t *testing.T, name, manifestAutoAI, uiJSON, props string) Plugin {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(filepath.Join(dir, ".codex-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"` + name + `","version":"1.0.0","autoai":{"apiVersion":"3"` + manifestAutoAI + `}}`
	files := map[string]string{".codex-plugin/plugin.json": manifest}
	if props != "" {
		files["env.schema.json"] = `{"type":"object","title":"` + name + `","properties":` + props + `}`
		uiJSON = `,"env":{"schema":"./env.schema.json"}` + uiJSON
	}
	files["ui.json"] = `{"apiVersion":"3"` + uiJSON + `}`
	for rel, body := range files {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pkg := plugintest.Load(t, dir)
	return Plugin{Commit: "c", Package: pkg, Grants: grantsOf(pkg.Manifest)}
}

const (
	svcProps = `{"SVC_TOKEN":{"type":"string","x-secret":true},"SVC_HOST":{"type":"string"},"SVC_PICK":{"type":"string"},
		"SVC_HOSTS":{"type":"array","x-itemId":"id","items":{"type":"object","properties":{"id":{"type":"string"},"password":{"type":"string","x-secret":true}}}}}`
	svcForm  = `,"settings":{"keys":["SVC_TOKEN","SVC_HOST","SVC_HOSTS"],"action":"save"}`
	llmProps = `{"PROV":{"type":"string"},"PROVIDERS":{"type":"array","x-itemId":"id","items":{"type":"object","properties":{
		"id":{"type":"string"},"provider":{"type":"string"},"baseUrl":{"type":"string"},
		"apiKey":{"type":"string","x-secret":true},"authToken":{"type":"string","x-secret":true},"defaultModel":{"type":"string"}}}}}`
	llmCaps = `,"capabilities":{"session":["model"]}`
)

func TestCheckEnvWrite(t *testing.T) {
	svc := statePlugin(t, "svc", "", "", svcProps)
	repo := statePlugin(t, "repo", "", "", `{"REPO":{"type":"string"}}`)
	llm := statePlugin(t, "llmx", llmCaps, "", llmProps)
	b := Bundle{User: "u", Plugins: []Plugin{llm, repo, svc}}
	cases := []struct {
		caller string
		patch  map[string]string
		ok     bool
	}{
		{"", map[string]string{KeyTerminal: "docker", KeyPermission: "plan", KeyCWD: "a"}, true},
		{"", map[string]string{"SVC_HOST": "h", "REPO": "r"}, true},
		{"", map[string]string{KeyModelAPIKey: "sk"}, false},
		{"", map[string]string{"UNKNOWN": "x"}, false},
		{"", map[string]string{"SVC_TOKEN": "t"}, false},
		{"", map[string]string{"SVC_HOSTS": "[]"}, false},
		{"svc", map[string]string{"SVC_HOST": "h", KeyCWD: "a"}, true},
		{"svc", map[string]string{"SVC_TOKEN": "t"}, false},
		{"svc", map[string]string{"REPO": "r"}, false},
		{"repo", map[string]string{KeyCWD: "a", "REPO": "r"}, true},
		{"repo", map[string]string{KeyPermission: "plan"}, false},
		{"repo", map[string]string{KeyTerminal: "docker"}, false},
		{"repo", map[string]string{KeyModel: "m"}, false},
		{"ghost", map[string]string{KeyCWD: "a"}, false},
		{"", map[string]string{KeyModel: "m"}, false},
		{"llmx", map[string]string{KeyModelProtocol: "openai", KeyModel: "m", KeyModelAPIKey: "sk", KeyModelAuthToken: "", "PROV": "p1"}, true},
		{"llmx", map[string]string{KeyPermission: "plan"}, false},
		{"", map[string]string{KeySessionKeepalive: "true"}, true},
		{"svc", map[string]string{KeySessionKeepalive: "1"}, true},
	}
	for _, c := range cases {
		err := b.CheckEnvWrite(c.caller, c.patch)
		if (err == nil) != c.ok {
			t.Fatalf("caller=%q patch=%v err=%v want ok=%v", c.caller, c.patch, err, c.ok)
		}
	}
}

func TestEnvVisible(t *testing.T) {
	svc := statePlugin(t, "svc", "", "", svcProps)
	obs := statePlugin(t, "obs", "", "", `{"OBS":{"type":"string"}}`)
	b := Bundle{User: "u", Plugins: []Plugin{obs, svc}}
	for _, c := range []struct {
		plugin, key string
		want        bool
	}{
		{"obs", KeyCWD, true}, {"obs", KeyModel, true}, {"obs", "OBS", true}, {"obs", "SVC_HOST", false}, {"obs", "SVC_TOKEN", false},
		{"svc", "OBS", false}, {"svc", "SVC_TOKEN", true}, {"obs", "UNKNOWN", false}, {"ghost", "SVC_HOST", false},
	} {
		if got := b.EnvVisible(c.plugin, c.key); got != c.want {
			t.Fatalf("EnvVisible(%s,%s)=%v", c.plugin, c.key, got)
		}
	}
}

func TestCheckEnvDecl(t *testing.T) {
	props := `{"A":{"type":"string"},"TOKEN":{"type":"string","x-secret":true}}`
	actions := `,"runtime":{"actions":{"save":{"command":{"default":["true"]}}}}`
	cases := []struct {
		name, autoai, ui, props string
		ok                      bool
	}{
		{"reserved", "", "", `{"CWD":{"type":"string"}}`, false},
		{"reserved-model", "", "", `{"LLM_MODEL":{"type":"string"}}`, false},
		{"settings", actions, `,"settings":{"keys":["A","TOKEN"],"action":"save"}`, props, true},
		{"settings-action-undeclared", actions, `,"settings":{"keys":["A"],"action":"ghost"}`, props, false},
		{"watch", "", `,"views":[{"id":"v","watchEnvKeys":["A","CWD","LLM_MODEL"],"content":{"entry":"./i.html"}}]`, props, true},
		{"watch-undeclared", "", `,"views":[{"id":"v","watchEnvKeys":["B"],"content":{"entry":"./i.html"}}]`, "", false},
	}
	for _, c := range cases {
		err := checkEnvDecl(statePlugin(t, "p", c.autoai, c.ui, c.props))
		if (err == nil) != c.ok {
			t.Fatalf("%s: err=%v want ok=%v", c.name, err, c.ok)
		}
	}
}

// TestOfficialPluginsLoad 插件群组里的插件都过加载期检查（env 声明、会话字段与设置动作、事件订阅），且键归属不冲突。
func TestOfficialPluginsLoad(t *testing.T) {
	root := plugintest.ClonesDir(t)
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var loaded []Plugin
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		files, _, err := plugintest.Collect(filepath.Join(root, e.Name()))
		if err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		p, err := (&Kernel{}).loadPlugin("bot", store.UserPlugin{Name: e.Name(), Commit: "c", Files: files}, Terminal{OS: "linux"})
		if err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		loaded = append(loaded, p)
	}
	if _, errs := claimNames(loaded, nil); len(errs) != 0 {
		t.Fatalf("name conflicts: %v", errs)
	}
	var pkgs []plugins.Package
	for _, p := range loaded {
		if p.Name() == "desktop" {
			pkgs = append(pkgs, p.Package)
		}
	}
	servers := plugins.DiscoverMCP(pkgs)
	if len(servers) != 1 || servers[0].Name != "computer" || servers[0].URL != "${AUTOAI_HTTP_ORIGIN}"+plugins.ComputerMCPPath ||
		servers[0].EnvHeaders["X-AutoAI-Session-Id"] != "AUTOAI_SESSION_ID" {
		t.Fatalf("desktop mcp=%+v", servers)
	}
	all := make([]plugins.Package, 0, len(loaded))
	for _, p := range loaded {
		all = append(all, p.Package)
	}
	for _, event := range []string{"question", "view.open", "file.open", "folder.open"} {
		if len(SubscribersOf(all, event, map[string]any{"plugin": "desktop"})) == 0 {
			t.Fatalf("no official plugin subscribes to %s", event)
		}
	}
}

func TestClaimNames(t *testing.T) {
	a := statePlugin(t, "a", "", "", `{"K":{"type":"string"}}`)
	b := statePlugin(t, "b", "", "", `{"K":{"type":"string"}}`)
	c := statePlugin(t, "c", "", "", `{"C":{"type":"string"}}`)
	d := statePlugin(t, "d", "", "", `{"D":{"type":"string"}}`)
	e := statePlugin(t, "e", "", "", `{"E":{"type":"string"}}`)
	c.Package.MCP = []mcp.ServerConfig{{Name: "computer", Type: "http", URL: "https://c"}}
	d.Package.MCP = []mcp.ServerConfig{{Name: "computer", Type: "http", URL: "https://d"}}
	e.Package.MCP = []mcp.ServerConfig{{Name: "other", Type: "http", URL: "https://e"}}
	kept, errs := claimNames([]Plugin{a, b, c, d, e}, nil)
	if len(kept) != 3 || kept[0].Name() != "a" || kept[1].Name() != "c" || kept[2].Name() != "e" {
		t.Fatalf("kept=%v", kept)
	}
	if len(errs) != 2 ||
		errs[0].Plugin != "b" || !strings.Contains(errs[0].Err, "环境变量 K 已归属插件 a") ||
		errs[1].Plugin != "d" || !strings.Contains(errs[1].Err, "MCP server computer 已归属插件 c") {
		t.Fatalf("errs=%v", errs)
	}
}

func stateKernel(t *testing.T, def config.Model) (*Kernel, *store.Store, Bundle) {
	t.Helper()
	st := store.NewFromDB(testdb.OpenDB(t))
	user := "kernel-state-" + strings.ReplaceAll(t.Name(), "/", "-")
	testBot := testBotID(t)
	svc := statePlugin(t, "svc", "", svcForm, svcProps)
	obs := statePlugin(t, "obs", "", "", `{"OBS":{"type":"string"}}`)
	llm := statePlugin(t, "llmx", llmCaps, "", llmProps)
	ctx := context.Background()
	if err := st.PatchBotEnv(ctx, user, testBot, map[string]any{
		"SVC_TOKEN": "t-1", "SVC_HOST": "h-1",
		"SVC_HOSTS": []any{map[string]any{"id": "a", "password": "pw-a"}},
		"PROVIDERS": []any{
			map[string]any{"id": "p1", "provider": "anthropic", "baseUrl": "https://a.test/", "apiKey": "k-1", "defaultModel": "m-1"},
			map[string]any{"id": "p2", "provider": "openai", "apiKey": "k-2", "defaultModel": "m-2"},
		},
		"ORPHAN": "x",
	}); err != nil {
		t.Fatal(err)
	}
	return New(st, st, testTerminals, def), st, Bundle{User: user, BotID: testBot, Terminal: Terminal{ID: "term-linux", OS: "linux", Workspace: "/home/autoai"}, Plugins: []Plugin{llm, obs, svc}}
}

func TestSessionEnvView(t *testing.T) {
	k, _, b := stateKernel(t, config.Model{})
	ctx := context.Background()
	env, err := k.SessionEnv(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(env) != 1 || env["SVC_HOST"] != "h-1" {
		t.Fatalf("user layer: env=%v", env)
	}
	env, err = k.SessionEnv(ctx, b, map[string]string{
		KeyCWD: "repo", "SVC_PICK": "a", "SVC_HOST": "s-1", "SVC_TOKEN": "stored", "JUNK": "x", KeyModelAPIKey: "leak",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		KeyCWD: "repo", "SVC_PICK": "a", "SVC_HOST": "s-1",
	}
	if len(env) != len(want) {
		t.Fatalf("env=%v", env)
	}
	for key, value := range want {
		if env[key] != value {
			t.Fatalf("%s=%q want %q (env=%v)", key, env[key], value, env)
		}
	}
	if _, err := k.BuildRuntimeSpec(ctx, b, nil, nil); !errors.As(err, new(ErrModel)) {
		t.Fatalf("runtime without any model: err=%v", err)
	}
}

func TestPluginEnvCarriesOnlyOwnSecrets(t *testing.T) {
	k, _, b := stateKernel(t, config.Model{})
	ctx := context.Background()
	svcEnv, err := k.PluginEnv(ctx, b, "svc", map[string]string{
		KeyModelProtocol: "anthropic", KeyModel: "m-1", KeyModelBaseURL: "https://a.test", KeyModelAPIKey: "k-1",
		"PROV": "p1", "SVC_TOKEN": "stored", "SVC_HOST": "s-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if svcEnv["SVC_TOKEN"] != "t-1" || svcEnv["SVC_HOST"] != "s-1" || svcEnv[KeyModel] != "m-1" {
		t.Fatalf("svc env=%v", svcEnv)
	}
	if svcEnv["SVC_HOSTS"] != `[{"id":"a","password":"pw-a"}]` {
		t.Fatalf("json value=%q", svcEnv["SVC_HOSTS"])
	}
	for _, key := range []string{"PROV", "PROVIDERS", "ORPHAN", KeyModelAPIKey, KeyModelAuthToken} {
		if _, ok := svcEnv[key]; ok {
			t.Fatalf("svc sees %s: %v", key, svcEnv)
		}
	}
	obsEnv, err := k.PluginEnv(ctx, b, "obs", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"SVC_TOKEN", "SVC_HOST", "SVC_HOSTS"} {
		if _, ok := obsEnv[key]; ok {
			t.Fatalf("obs sees svc key %s: %v", key, obsEnv)
		}
	}
}

func TestReadUserEnvMasksSecrets(t *testing.T) {
	k, _, b := stateKernel(t, config.Model{})
	got, err := k.ReadUserEnv(context.Background(), b, "svc")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"SVC_TOKEN": SecretMask,
		"SVC_HOST":  "h-1",
		"SVC_HOSTS": []any{map[string]any{"id": "a", "password": SecretMask}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%#v want=%#v", got, want)
	}
	if _, err := k.ReadUserEnv(context.Background(), b, "ghost"); err == nil {
		t.Fatal("ghost plugin must fail")
	}
}

func TestSettingsInputRestoresMaskedSecrets(t *testing.T) {
	k, _, b := stateKernel(t, config.Model{})
	ctx := context.Background()
	got, err := k.SettingsInput(ctx, b, "svc", map[string]any{
		"SVC_TOKEN": SecretMask,
		"SVC_HOST":  "",
		"SVC_HOSTS": []any{
			map[string]any{"id": "a", "password": SecretMask},
			map[string]any{"id": "b", "password": "pw-b"},
			map[string]any{"id": "c", "password": SecretMask},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"SVC_TOKEN": "t-1",
		"SVC_HOST":  "",
		"SVC_HOSTS": []any{
			map[string]any{"id": "a", "password": "pw-a"},
			map[string]any{"id": "b", "password": "pw-b"},
			map[string]any{"id": "c"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%#v want=%#v", got, want)
	}
	for name, c := range map[string]struct {
		plugin string
		patch  map[string]any
	}{
		"key outside the form":   {"svc", map[string]any{"SVC_PICK": "a"}},
		"another plugin's key":   {"svc", map[string]any{"PROV": "p1"}},
		"plugin without the key": {"obs", map[string]any{"SVC_HOST": "h"}},
		"unknown plugin":         {"ghost", map[string]any{"SVC_HOST": "h"}},
	} {
		if _, err := k.SettingsInput(ctx, b, c.plugin, c.patch); err == nil {
			t.Fatalf("%s: want error", name)
		}
	}
}

func TestWriteUserEnv(t *testing.T) {
	k, st, b := stateKernel(t, config.Model{})
	ctx := context.Background()
	if err := k.WriteUserEnv(ctx, b, "svc", map[string]any{
		"SVC_PICK":  "a",
		"SVC_TOKEN": "t-2",
		"SVC_HOST":  "",
		"SVC_HOSTS": []any{map[string]any{"id": "b", "password": "pw-b"}},
	}); err != nil {
		t.Fatal(err)
	}
	saved, err := st.GetBotEnv(ctx, b.User, b.BotID)
	if err != nil {
		t.Fatal(err)
	}
	if saved["SVC_PICK"] != "a" || saved["SVC_TOKEN"] != "t-2" {
		t.Fatalf("plugin write: %v", saved)
	}
	if _, ok := saved["SVC_HOST"]; ok {
		t.Fatalf("empty string must delete: %v", saved)
	}
	if !reflect.DeepEqual(saved["SVC_HOSTS"], []any{map[string]any{"id": "b", "password": "pw-b"}}) {
		t.Fatalf("hosts=%#v", saved["SVC_HOSTS"])
	}
	for name, c := range map[string]struct {
		plugin string
		patch  map[string]any
	}{
		"another plugin's key":       {"obs", map[string]any{"SVC_HOST": "h"}},
		"clear another plugin's key": {"obs", map[string]any{"SVC_HOST": ""}},
		"undeclared key":             {"svc", map[string]any{"OBS": "o"}},
		"string key gets an array":   {"svc", map[string]any{"SVC_HOST": []any{"a"}}},
		"array key gets a string":    {"svc", map[string]any{"SVC_HOSTS": "[]"}},
		"unknown plugin":             {"ghost", map[string]any{"SVC_HOST": "h"}},
	} {
		if err := k.WriteUserEnv(ctx, b, c.plugin, c.patch); err == nil {
			t.Fatalf("%s: want error", name)
		}
	}
	if err := st.PatchBotEnv(ctx, b.User, b.BotID, map[string]any{"LEGACY_GONE": "old"}); err != nil {
		t.Fatal(err)
	}
	if err := k.WriteUserEnv(ctx, b, "svc", map[string]any{"LEGACY_GONE": ""}); err != nil {
		t.Fatalf("clear ownerless undeclared: %v", err)
	}
	saved, err = st.GetBotEnv(ctx, b.User, b.BotID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := saved["LEGACY_GONE"]; ok {
		t.Fatalf("ownerless undeclared empty must delete: %v", saved)
	}
}

func TestModelBinding(t *testing.T) {
	def := config.Model{Protocol: "openai", BaseURL: "https://d.test/", Model: "d-1", APIKey: "dk"}
	k, _, b := stateKernel(t, def)
	ctx := context.Background()

	view, err := k.SessionEnv(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	if view[KeyModelProtocol] != "openai" || view[KeyModel] != "d-1" || view[KeyModelBaseURL] != "https://d.test" || view[KeyModelAPIKey] != "" {
		t.Fatalf("default view=%v", view)
	}
	run, err := k.BuildRuntimeSpec(ctx, b, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if run.Model != (RuntimeModel{Protocol: "openai", BaseURL: "https://d.test", Name: "d-1", APIKey: "dk"}) || run.Env[KeyModelAPIKey] != "" || run.Env["SVC_TOKEN"] != "" {
		t.Fatalf("default runtime=%+v", run)
	}

	stored := map[string]string{
		"PROV": "p1", KeyModelProtocol: "anthropic", KeyModelBaseURL: "https://a.test/", KeyModel: "m-1", KeyModelAPIKey: "k-1",
	}
	view, err = k.SessionEnv(ctx, b, stored)
	if err != nil {
		t.Fatal(err)
	}
	if view[KeyModelProtocol] != "anthropic" || view[KeyModel] != "m-1" || view[KeyModelBaseURL] != "https://a.test/" || view["PROV"] != "p1" {
		t.Fatalf("session view=%v", view)
	}
	for _, key := range []string{KeyModelAPIKey, KeyModelAuthToken} {
		if _, ok := view[key]; ok {
			t.Fatalf("view carries %s: %v", key, view)
		}
	}
	run, err = k.BuildRuntimeSpec(ctx, b, stored, nil)
	if err != nil {
		t.Fatal(err)
	}
	if run.Model != (RuntimeModel{Protocol: "anthropic", BaseURL: "https://a.test", Name: "m-1", APIKey: "k-1"}) || run.Env[KeyModel] != "m-1" || run.Env[KeyModelAPIKey] != "" {
		t.Fatalf("session runtime=%+v", run)
	}

	for name, bad := range map[string]map[string]string{
		"no model":     {KeyModelProtocol: "openai", KeyModelBaseURL: "https://a.test", KeyModelAPIKey: "k"},
		"bad protocol": {KeyModelProtocol: "gemini", KeyModelBaseURL: "https://a.test", KeyModel: "m", KeyModelAPIKey: "k"},
	} {
		if _, err := k.BuildRuntimeSpec(ctx, b, bad, nil); !errors.As(err, new(ErrModel)) {
			t.Fatalf("%s: session model must not fall back to the default: err=%v", name, err)
		}
	}
	noCred := map[string]string{KeyModelProtocol: "anthropic", KeyModelBaseURL: "https://a.test", KeyModel: "m-1"}
	if _, err := k.BuildRuntimeSpec(ctx, b, noCred, nil); err != nil {
		t.Fatalf("empty credential allowed: %v", err)
	}
	realtimeStored := map[string]string{
		KeyModelProtocol: "realtime-sts",
		KeyModelBaseURL:  "wss://v.example/v1/realtime",
		KeyModel:         "qwen3-omni",
		KeyModelAPIKey:   "vk",
	}
	run, err = k.BuildRuntimeSpec(ctx, b, realtimeStored, nil)
	if err != nil {
		t.Fatal(err)
	}
	if run.Model.Protocol != "realtime-sts" || run.Model.Name != "qwen3-omni" {
		t.Fatalf("realtime runtime=%+v", run.Model)
	}
	if err := New(nil, nil, testTerminals, config.Model{Protocol: "openai", Model: "m"}).CheckDefaultModel(); err == nil {
		t.Fatal("incomplete default model must fail")
	}
	if err := New(nil, nil, testTerminals, config.Model{}).CheckDefaultModel(); err != nil {
		t.Fatalf("empty default model: %v", err)
	}
}

func TestContributionsEnvVisibleOmitsSecrets(t *testing.T) {
	svc := statePlugin(t, "svc", "", "", svcProps)
	got := HostContributions(Bundle{User: "u", Plugins: []Plugin{svc}})["envVisible"].(map[string][]string)["svc"]
	keys := strings.Join(got, ",")
	if !strings.Contains(keys, "SVC_HOST") || !strings.Contains(keys, KeyModel) {
		t.Fatalf("envVisible=%v", got)
	}
	for _, key := range []string{"SVC_TOKEN", KeyModelAPIKey, KeyModelAuthToken} {
		if strings.Contains(","+keys+",", ","+key+",") {
			t.Fatalf("envVisible lists %s: %v", key, got)
		}
	}
}
