package kernel

import (
	"context"
	"strings"
	"testing"

	"autoai/agent/internal/agentloop/plugins/plugintest"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/testdb"
)

// runtimePlugin 带环境变量、会话条字段、技能与 .mcp.json 的插件包。
func runtimePlugin(t *testing.T) Plugin {
	t.Helper()
	dir := t.TempDir()
	plugintest.Write(t, dir, map[string]string{
		".codex-plugin/plugin.json": `{"name":"svc","version":"1.0.0","skills":"./skills/","mcpServers":"./.mcp.json","autoai":{"apiVersion":"3","runtime":{"actions":{"pick":{"command":{"default":["true"]}}}}}}`,
		"ui.json": `{"apiVersion":"3","sessionFields":[{"id":"pick","envKey":"SVC_PICK","action":"pick","content":{}}],
			"env":{"schema":"./env.schema.json"}}`,
		"env.schema.json":         `{"type":"object","properties":{"SVC_PICK":{"type":"string"},"SVC_TOKEN":{"type":"string","x-secret":true},"SVC_HOST":{"type":"string"}}}`,
		"skills/svc-run/SKILL.md": "---\ndescription: Run svc jobs.\n---\n# svc-run\n",
		"skills/svc-run/run.sh":   "echo run\n",
		".mcp.json":               `{"mcpServers":{"svc-api":{"type":"http","url":"${AUTOAI_HTTP_ORIGIN}/svc/${SVC_HOST}","http_headers":{"X-Token":"${SVC_TOKEN}"}}}}`,
	})
	pkg := plugintest.Load(t, dir)
	return Plugin{Commit: "c", Package: pkg, Grants: grantsOf(pkg.Manifest)}
}

func TestBuildRuntimeSpec(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	user := "kernel-runtime-" + t.Name()
	ctx := context.Background()
	botID := "bot-" + user
	if err := st.PatchBotEnv(ctx, user, botID, map[string]any{"SVC_TOKEN": "t-1", "SVC_HOST": "h-1"}); err != nil {
		t.Fatal(err)
	}
	k := New(st, st, testTerminals, config.Model{Protocol: "openai", BaseURL: "https://d.test/", Model: "d-1", APIKey: "dk"})
	svc := runtimePlugin(t)
	b := Bundle{User: user, BotID: botID, Terminal: Terminal{ID: "win-01", OS: "windows", Workspace: `C:\ws`}, Plugins: []Plugin{svc}}
	spec, err := k.BuildRuntimeSpec(ctx, b, map[string]string{"SVC_PICK": "a", KeyModelAPIKey: "leak"}, map[string]string{"AUTOAI_HTTP_ORIGIN": "http://gw"})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Model != (RuntimeModel{Protocol: "openai", BaseURL: "https://d.test", Name: "d-1", APIKey: "dk"}) {
		t.Fatalf("model=%+v", spec.Model)
	}
	sessionContext := spec.SessionContext()
	if !strings.Contains(sessionContext, "SVC_PICK=a") || !strings.Contains(sessionContext, "SVC_HOST=h-1") {
		t.Fatalf("session context lacks the selections:\n%s", sessionContext)
	}
	for _, leak := range []string{"t-1", "leak", "dk", "AUTOAI_", KeyModelProtocol} {
		if strings.Contains(sessionContext, leak) {
			t.Fatalf("session context carries %q:\n%s", leak, sessionContext)
		}
	}
	if len(spec.Skills) != 2 ||
		spec.Skills[0].Name != "plugin" ||
		spec.Skills[1].Name != "svc-run" || spec.Skills[1].Description != "Run svc jobs." ||
		spec.Skills[1].Dir != "autoai-plugins/svc/skills/svc-run" || spec.Skills[1].Path != `C:\ws\autoai-plugins\svc\skills\svc-run` {
		t.Fatalf("skills=%+v", spec.Skills)
	}
	if len(spec.MCP) != 1 || spec.MCP[0].Name != "svc-api" || spec.MCP[0].URL != "${AUTOAI_HTTP_ORIGIN}/svc/${SVC_HOST}" {
		t.Fatalf("mcp=%+v", spec.MCP)
	}
	wantEnv := map[string]string{
		"SVC_PICK": "a", "SVC_HOST": "h-1", "AUTOAI_HTTP_ORIGIN": "http://gw",
		KeyModelProtocol: "openai", KeyModelBaseURL: "https://d.test", KeyModel: "d-1",
		"AUTOAI_PLUGIN_ROOT_SVC": `C:\ws\autoai-plugins\svc`, "AUTOAI_SKILL_DIR_SVC_RUN": spec.Skills[1].Path,
		"AUTOAI_SKILL_DIR_PLUGIN": spec.Skills[0].Path,
		PluginRootsEnv:            `C:\ws\autoai-plugins\svc`,
	}
	for key, value := range wantEnv {
		if spec.Env[key] != value {
			t.Fatalf("%s=%q want %q (env=%v)", key, spec.Env[key], value, spec.Env)
		}
	}
	for key, value := range spec.Env {
		if value == "dk" || value == "t-1" || value == "leak" {
			t.Fatalf("env carries a secret at %s: %v", key, spec.Env)
		}
	}
}

func TestSessionContextOmitsModelRecordID(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	plugintest.Write(t, dir, map[string]string{
		".codex-plugin/plugin.json": `{"name":"llm","version":"1.0.0","autoai":{"apiVersion":"3","capabilities":{"session":["model"]}}}`,
		"ui.json":                   `{"apiVersion":"3","env":{"schema":"./env.schema.json"}}`,
		"env.schema.json":           `{"type":"object","properties":{"LLM_PROVIDER_ID":{"type":"string"},"SVC_PICK":{"type":"string"}}}`,
	})
	pkg := plugintest.Load(t, dir)
	spec := RuntimeSpec{
		Bundle: Bundle{Plugins: []Plugin{{Package: pkg, Grants: grantsOf(pkg.Manifest)}}},
		Env: map[string]string{
			KeyCWD:                    "/work",
			"SVC_PICK":                "desk",
			KeyModelProviderID:        "z-ai/glm-5.3-flash",
			KeySubtaskModelProviderID: "pool",
			KeyModel:                  "openai/gpt-6.3-astra-cpr",
		},
	}
	got := spec.SessionContext()
	if !strings.Contains(got, "CWD=/work") || !strings.Contains(got, "SVC_PICK=desk") {
		t.Fatalf("selections missing:\n%s", got)
	}
	for _, leak := range []string{"LLM_PROVIDER_ID", "z-ai/glm-5.3-flash", "LLM_SUBTASK_PROVIDER_ID", "LLM_MODEL", "gpt-6.3"} {
		if strings.Contains(got, leak) {
			t.Fatalf("session context carries %q:\n%s", leak, got)
		}
	}
}

func TestBuildRuntimeSpecRequiresWorkspace(t *testing.T) {
	k := New(nil, nil, testTerminals, config.Model{Protocol: "openai", Model: "m"})
	b := Bundle{User: "u", Terminal: Terminal{ID: "mac-01", OS: "macos"}}
	if _, err := k.BuildRuntimeSpec(context.Background(), b, nil, nil); err == nil || !strings.Contains(err.Error(), "工作空间") {
		t.Fatalf("err=%v", err)
	}
}
