package channel

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"autoai/agent/internal/agentloop"
	"autoai/agent/internal/agentloop/mcp"
	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/agentloop/plugins/plugintest"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/desktop/desktoptest"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/runner"
)

// equivalenceSpec 一份带技能、插件 MCP、插件目录键与模型凭据的运行时输入；插件克隆在工作空间 ws 的 autoai-plugins/svc/。
// httpOrigin 同时作终端回调与本机 host MCP（测试里用 stub）。
func equivalenceSpec(t *testing.T, ws, httpOrigin string) kernel.RuntimeSpec {
	t.Helper()
	root := filepath.Join(ws, plugins.WorkspaceDir, "svc")
	plugintest.Write(t, root, map[string]string{
		".codex-plugin/plugin.json": `{"name":"svc","version":"1.0.0","skills":"./skills/","autoai":{"apiVersion":"3"}}`,
		"skills/svc-run/SKILL.md":   "---\ndescription: Run svc jobs.\n---\n# svc-run\n",
		"skills/svc-run/run.sh":     "echo run\n",
	})
	term := kernel.Terminal{ID: "term-linux", OS: "linux", Workspace: ws}
	plugin := kernel.Plugin{Commit: "c", Package: plugintest.Load(t, root)}
	bundle := kernel.Bundle{User: "u1", Terminal: term, Plugins: []kernel.Plugin{plugin}}
	skillDir := path.Join(plugin.Dir(), "skills", "svc-run")
	env := map[string]string{
		"SVC_HOST":                    "h-1",
		"CWD":                         "/work/repo",
		"WS_PERMISSION_MODE":          "default",
		"AUTOAI_HTTP_ORIGIN":          httpOrigin,
		"AUTOAI_LOOPBACK_HTTP_ORIGIN": httpOrigin,
		"AUTOAI_SESSION_ID":           "s-eq",
		"LLM_PROVIDER":                "openai",
		"LLM_MODEL":                   "m-1",
		"AUTOAI_PLUGIN_ROOT_SVC":      term.Path(plugin.Dir()),
		"AUTOAI_SKILL_DIR_SVC_RUN":    term.Path(skillDir),
		kernel.KeyPromptSessionRules:  "Be concise.",
		kernel.KeyPromptEnvironment:   "Prefer tabs.",
	}
	return kernel.RuntimeSpec{
		Bundle: bundle,
		Skills: []kernel.RuntimeSkill{{Name: "svc-run", Description: "Run svc jobs.", Dir: skillDir, Path: term.Path(skillDir)}},
		MCP:    []mcp.ServerConfig{{Name: "svc-api", Type: "http", URL: "${AUTOAI_HTTP_ORIGIN}/svc/${SVC_HOST}"}},
		Env:    env,
		Model:  kernel.RuntimeModel{Protocol: "openai", BaseURL: "https://m.test/v1", Name: "m-1", APIKey: "k-secret", AuthToken: "t-secret"},
	}
}

func startEquivalenceHostMCP(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
		}
		_ = json.Unmarshal(body, &req)
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "autoai-host", "version": "1.0.0"},
			}
		case "tools/list":
			result = map[string]any{"tools": []any{
				map[string]any{"name": "Emit", "description": "broadcast", "inputSchema": map[string]any{"type": "object"}},
			}}
		default:
			result = map[string]any{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestRuntimeAdaptersEquivalent 同一运行时输入经 agentloop 与 cursor-acp 两个适配器，会话上下文、技能、工具、环境、模型逐项相同，
// 两侧进程环境与写进工作区的文件都不含模型凭据。
func TestRuntimeAdaptersEquivalent(t *testing.T) {
	workspace := t.TempDir()
	host := startEquivalenceHostMCP(t)
	spec := equivalenceSpec(t, workspace, host.URL)
	desk := desktoptest.NewLocalDesktop("u1", workspace)
	ctx := context.Background()

	sess, err := agentloop.Open(ctx, agentloop.OpenOptions{
		SessionID: "s-eq",
		UserID:    "u1",
		CWD:       workspace,
		Snapshot:  runner.RuntimeConfigSnapshot{Spec: spec},
		Desktop:   desk,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	loop := sess.RuntimeView()

	launch, err := cursorLaunchOf(spec, desk, workspace)
	if err != nil {
		t.Fatal(err)
	}
	if err := SyncCursorSkills(ctx, launch.Skills); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"type": "prompt", "text": "go"})
	sessionContext := spec.SessionContext()
	cursorPrefix := kernel.CursorPromptPrefix(sessionContext, spec.Env, "")
	cursorPrompt := promptTextFromPayload(prependTextToPromptPayload(payload, cursorPrefix))

	t.Run("session context", func(t *testing.T) {
		if !strings.Contains(sessionContext, "CWD=/work/repo") || !strings.Contains(loop.SystemPrompt, sessionContext) || !strings.HasPrefix(cursorPrompt, cursorPrefix) {
			t.Fatalf("agentloop prompt:\n%s\ncursor prompt:\n%s", loop.SystemPrompt, cursorPrompt)
		}
		if strings.Contains(sessionContext, kernel.KeyPromptSessionRules) || strings.Contains(sessionContext, "Be concise.") {
			t.Fatalf("prompt sections must not appear as SessionContext KEY=value:\n%s", sessionContext)
		}
		if !strings.Contains(loop.SystemPrompt, "Be concise.") || !strings.Contains(loop.SystemPrompt, "Prefer tabs.") {
			t.Fatalf("agentloop missing prompt notes:\n%s", loop.SystemPrompt)
		}
		if !strings.Contains(cursorPrompt, "Be concise.") || !strings.Contains(cursorPrompt, "Prefer tabs.") {
			t.Fatalf("cursor missing prompt notes:\n%s", cursorPrompt)
		}
	})

	t.Run("skills", func(t *testing.T) {
		var cursorSkills []string
		entries, err := os.ReadDir(filepath.Join(workspace, ".cursor", "skills"))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() {
				cursorSkills = append(cursorSkills, e.Name())
			}
		}
		sort.Strings(cursorSkills)
		if strings.Join(cursorSkills, ",") != strings.Join(loop.Skills, ",") || strings.Join(loop.Skills, ",") != "svc-run" {
			t.Fatalf("cursor=%v agentloop=%v", cursorSkills, loop.Skills)
		}
		for _, rel := range []string{"SKILL.md", "run.sh"} {
			want, _ := os.ReadFile(filepath.Join(spec.Skills[0].Path, rel))
			got, err := os.ReadFile(filepath.Join(workspace, ".cursor", "skills", "svc-run", rel))
			if err != nil || string(got) != string(want) {
				t.Fatalf("%s: got %q err=%v", rel, got, err)
			}
		}
	})

	t.Run("mcp", func(t *testing.T) {
		if _, err := os.Stat(filepath.Join(workspace, ".cursor", "mcp.json")); !os.IsNotExist(err) {
			t.Fatalf("cursor MCP goes through ACP session params; .cursor/mcp.json stat err=%v", err)
		}
		cursor := map[string]string{}
		for _, c := range launch.MCP {
			cursor[strings.TrimPrefix(c.Name, "autoai-")] = c.URL + " " + c.Headers["X-AutoAI-Session-Id"]
		}
		agent := map[string]string{}
		for _, c := range loop.MCP {
			agent[strings.TrimPrefix(c.Name, "autoai-")] = c.URL + " " + c.Headers["X-AutoAI-Session-Id"]
		}
		wantSvc := host.URL + "/svc/h-1 "
		wantHost := app.HostMCPURL(host.URL) + " s-eq"
		if len(cursor) != 2 || len(agent) != 2 || cursor["svc-api"] != agent["svc-api"] || cursor["host"] != agent["host"] ||
			agent["svc-api"] != wantSvc || agent["host"] != wantHost {
			t.Fatalf("cursor=%v agentloop=%v wantSvc=%q wantHost=%q", cursor, agent, wantSvc, wantHost)
		}
	})

	t.Run("env", func(t *testing.T) {
		if len(launch.Env) != len(loop.Env) {
			t.Fatalf("cursor=%v\nagentloop=%v", launch.Env, loop.Env)
		}
		for key, value := range launch.Env {
			if loop.Env[key] != value {
				t.Fatalf("%s: cursor=%q agentloop=%q", key, value, loop.Env[key])
			}
		}
		for _, env := range []map[string]string{launch.Env, loop.Env} {
			for key, value := range env {
				if strings.Contains(value, "k-secret") || strings.Contains(value, "t-secret") {
					t.Fatalf("env %s carries a model credential", key)
				}
			}
		}
	})

	t.Run("model", func(t *testing.T) {
		m := loop.Model
		if m.Model != launch.Model || m.APIKey != launch.APIKey || m.AuthToken != launch.AuthToken ||
			m.Model != "m-1" || m.APIKey != "k-secret" || m.AuthToken != "t-secret" {
			t.Fatalf("agentloop=%+v cursor=%+v", m, launch)
		}
	})

	t.Run("workspace files carry no credentials", func(t *testing.T) {
		err := filepath.Walk(filepath.Join(workspace, ".cursor"), func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if strings.Contains(string(raw), "k-secret") || strings.Contains(string(raw), "t-secret") {
				t.Fatalf("%s carries a model credential", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}
