package runtimepkg

import (
	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/plugingit"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/auth"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/desktop/desktoptest"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/testdb"
)

// newTerminalEventModule 构造按终端投递事件用的模块；online 为 terminalDirectory 报告的在线终端。
func newTerminalEventModule(t *testing.T, st *store.Store, user string, online ...desktop.TerminalView) *Module {
	t.Helper()
	stub := &testDesktopEnsurer{
		desk:   desktoptest.NewLocalDesktop(user, workspaceRoot(user)),
		online: online,
	}
	// 与 cmd/agent 一样把 store 交给插件 git 服务；rows 为空时 TerminalReady 对齐插件会空指针。
	m := NewModule(stub, plugingit.New(st, "", "", "", nil), nil)
	if err := m.Init(&app.AppContext{
		Store: st, Config: config.Config{AgentsRoot: testAgentsRoot, HTTPOrigin: "http://gw.test"},
	}); err != nil {
		t.Fatal(err)
	}
	m.kernel = kernel.New(m.ctx.Store, m.ctx.Store, testTerminals{}, config.Model{})
	return m
}

// waitTerminalCalls 等到该插件至少 want 条调用记录且都不在 running。
func waitTerminalCalls(t *testing.T, m *Module, user, plugin string, want int) []TerminalCall {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		calls := m.TerminalCalls(user, plugin, "")
		if len(calls) >= want {
			running := false
			for _, call := range calls {
				if call.Status == TerminalCallRunning {
					running = true
				}
			}
			if !running {
				return calls
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("terminal calls=%v, want %d finished", m.TerminalCalls(user, plugin, ""), want)
	return nil
}

func echoedTerminalRequest(t *testing.T, call TerminalCall) map[string]any {
	t.Helper()
	if call.Status != TerminalCallDone {
		t.Fatalf("call=%+v", call)
	}
	req, ok := call.Result["request"].(map[string]any)
	if !ok {
		t.Fatalf("result=%#v", call.Result)
	}
	return req
}

// bindTestBot 把用户同名的 bot 主会话绑到这台终端，终端级事件按这个绑定投递。
func bindTestBot(t *testing.T, st *store.Store, user, terminal, label string) {
	t.Helper()
	ctx := context.Background()
	sessionID := "sess-" + user
	if _, err := st.InsertBotID(ctx, user, user, "助手"); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureSessionOverrideEnv(ctx, user, sessionID); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertSessionOverrideEnv(ctx, user, sessionID, map[string]string{
		"WS_WORKSPACE_DEVICE":       terminal,
		"WS_WORKSPACE_DEVICE_LABEL": label,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.BindBotSession(ctx, user, user, sessionID); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSessionBotID(ctx, user, sessionID, user); err != nil {
		t.Fatal(err)
	}
}

// TestTerminalReadyRequest 终端级请求：session 为 null、terminal.workspace 有值、
// env 是这台终端的 WS_WORKSPACE_DEVICE / LABEL 与本插件用户级键，不带会话标记。
func TestTerminalReadyRequest(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	user := "termready"
	ctx := context.Background()
	seedActionPlugin(t, st, user, "termdemo", `{"apiVersion":"3","env":{"schema":"./env.schema.json"},"on":[{"event":"terminal.ready","action":"echo"}]}`,
		`{"DEMO_KEY":{"type":"string"}}`, "echo")
	if err := st.PatchBotEnv(ctx, user, user, map[string]any{"DEMO_KEY": "user-value"}); err != nil {
		t.Fatal(err)
	}
	bindTestBot(t, st, user, "rt-term0000000001", "研发机")
	m := newTerminalEventModule(t, st, user, desktop.TerminalView{ID: "rt-term0000000001", Label: "研发机", Online: true, WorkspaceOk: true})

	m.TerminalReady(ctx, user, "rt-term0000000001")
	calls := waitTerminalCalls(t, m, user, "termdemo", 1)
	req := echoedTerminalRequest(t, calls[0])

	if req["session"] != nil {
		t.Fatalf("terminal call must carry session=null: %v", req["session"])
	}
	checks := map[string][2]any{
		"terminal.id":        {field(req, "terminal", "id"), "rt-term0000000001"},
		"terminal.workspace": {field(req, "terminal", "workspace"), workspaceRoot(user)},
		"input.event":        {field(req, "input", "event"), kernel.EventTerminalReady},
		"env.device":         {field(req, "env", "WS_WORKSPACE_DEVICE"), "rt-term0000000001"},
		"env.label":          {field(req, "env", "WS_WORKSPACE_DEVICE_LABEL"), "研发机"},
		"env.demo":           {field(req, "env", "DEMO_KEY"), "user-value"},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Fatalf("%s=%v want %v (request=%v)", name, c[0], c[1], req)
		}
	}
	if _, ok := field(req, "env").(map[string]any)["AUTOAI_SESSION_ID"]; ok {
		t.Fatalf("terminal call must not carry AUTOAI_SESSION_ID: %v", field(req, "env"))
	}
	if calls[0].Terminal != "rt-term0000000001" || calls[0].Action != "echo" || calls[0].Event != kernel.EventTerminalReady {
		t.Fatalf("call=%+v", calls[0])
	}
}

// TestTerminalEventPatch envPatch.user 生效，envPatch.session 忽略且不报错。
func TestTerminalEventPatch(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	user := "termpatch"
	ctx := context.Background()
	seedActionPlugin(t, st, user, "termdemo", `{"apiVersion":"3","env":{"schema":"./env.schema.json"},"on":[{"event":"terminal.ready","action":"echo"}]}`,
		`{"DEMO_KEY":{"type":"string"}}`, "echo")
	m := newTerminalEventModule(t, st, user, desktop.TerminalView{ID: "rt-patch000000001", Label: "win", Online: true, WorkspaceOk: true})

	n := m.dispatchTerminalEvent(user, user, "rt-patch000000001", kernel.EventTerminalReady, map[string]any{
		"event": kernel.EventTerminalReady,
		"envPatch": map[string]any{
			"user":    map[string]any{"DEMO_KEY": "patched"},
			"session": map[string]any{"DEMO_KEY": "ignored"},
		},
	}, "")
	if n != 1 {
		t.Fatalf("dispatched=%d", n)
	}
	calls := waitTerminalCalls(t, m, user, "termdemo", 1)
	if calls[0].Status != TerminalCallDone || calls[0].Error != "" {
		t.Fatalf("terminal call must ignore envPatch.session, got %+v", calls[0])
	}
	env, err := st.GetBotEnv(ctx, user, user)
	if err != nil {
		t.Fatal(err)
	}
	if env["DEMO_KEY"] != "patched" {
		t.Fatalf("envPatch.user not applied: %v", env)
	}
}

// TestPluginSettingsChangedBoundTerminal 设置变更只投给该插件订阅者，且只到这个 bot 绑定的终端。
func TestPluginSettingsChangedBoundTerminal(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	user := "termsettings"
	ui := `{"apiVersion":"3","on":[{"event":"plugin.settings.changed","action":"echo"}]}`
	seedActionPlugin(t, st, user, "alpha", ui, "", "echo")
	seedActionPlugin(t, st, user, "beta", ui, "", "echo")
	bindTestBot(t, st, user, "rt-linux000000001", "linux")
	m := newTerminalEventModule(t, st, user,
		desktop.TerminalView{ID: "rt-linux000000001", Label: "linux", Online: true, WorkspaceOk: true},
		desktop.TerminalView{ID: "rt-win00000000001", Label: "win", Online: true, WorkspaceOk: true},
	)

	m.PluginSettingsChanged(user, user, "alpha", []string{"ALPHA_KEY"})
	calls := waitTerminalCalls(t, m, user, "alpha", 1)
	seen := map[string]bool{}
	for _, call := range calls {
		req := echoedTerminalRequest(t, call)
		seen[call.Terminal] = true
		if call.Event != kernel.EventPluginSettingsChanged {
			t.Fatalf("call=%+v", call)
		}
		keys, _ := field(req, "input", "keys").([]any)
		if len(keys) != 1 || keys[0] != "ALPHA_KEY" {
			t.Fatalf("input.keys=%v", field(req, "input", "keys"))
		}
		if got := field(req, "env", "WS_WORKSPACE_DEVICE"); got != call.Terminal {
			t.Fatalf("env device=%v want %s", got, call.Terminal)
		}
	}
	if !seen["rt-linux000000001"] || seen["rt-win00000000001"] || len(calls) != 1 {
		t.Fatalf("settings change reaches the bot terminal only: %v", seen)
	}
	if beta := m.TerminalCalls(user, "beta", ""); len(beta) != 0 {
		t.Fatalf("saving alpha must not trigger beta: %v", beta)
	}
}

// recordScript 记录每次执行并与上一轮重叠时标 overlap。
const recordScript = `import json, os, sys, time
req = json.loads(sys.stdin.readline())
root = os.getcwd()
with open(os.path.join(root, "runs.log"), "a") as f:
    f.write("start %s\n" % time.time())
try:
    fd = os.open(os.path.join(root, "run.lock"), os.O_CREAT | os.O_EXCL | os.O_WRONLY)
    os.close(fd)
    with open(os.path.join(root, "runs.log"), "a") as f:
        f.write("no-overlap\n")
except FileExistsError:
    with open(os.path.join(root, "runs.log"), "a") as f:
        f.write("overlap\n")
time.sleep(0.4)
try:
    os.remove(os.path.join(root, "run.lock"))
except OSError:
    pass
with open(os.path.join(root, "runs.log"), "a") as f:
    f.write("end %s\n" % time.time())
print(json.dumps({"v": 1, "result": {"ok": True}}))
`

// TestTerminalEventsSerialized 同一（插件, 终端）串行：连续 3 次事件最多补跑 1 次，不并发。
func TestTerminalEventsSerialized(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	user := "termqueue"
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".codex-plugin", "plugin.json"),
		`{"name":"termqueue","version":"1.0.0","autoai":{"apiVersion":"3","runtime":{"actions":{"run":{"command":{"default":["python3","scripts/record.py"]}}}}}}`, 0o644)
	writeFile(t, filepath.Join(root, "ui.json"), `{"apiVersion":"3","on":[{"event":"terminal.ready","action":"run"}]}`, 0o644)
	writeFile(t, filepath.Join(root, "scripts", "record.py"), recordScript, 0o644)
	seedRelease(t, st, user, "termqueue", root)
	m := newTerminalEventModule(t, st, user, desktop.TerminalView{ID: "rt-queue000000001", Label: "linux", Online: true, WorkspaceOk: true})

	input := map[string]any{"event": kernel.EventTerminalReady}
	for i := 0; i < 3; i++ {
		m.dispatchTerminalEvent(user, user, "rt-queue000000001", kernel.EventTerminalReady, input, "")
	}

	logPath := filepath.Join(workspaceRoot(user), plugins.PluginCloneDir(user, "termqueue"), "runs.log")
	deadline := time.Now().Add(15 * time.Second)
	var lines []string
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(logPath)
		if err == nil {
			lines = strings.Split(strings.TrimSpace(string(raw)), "\n")
			starts, ends := 0, 0
			for _, line := range lines {
				if strings.HasPrefix(line, "start ") {
					starts++
				}
				if strings.HasPrefix(line, "end ") {
					ends++
				}
			}
			if starts == 2 && ends == 2 {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(lines) == 0 {
		t.Fatal("action never ran")
	}
	starts, ends := 0, 0
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "start "):
			starts++
		case strings.HasPrefix(line, "end "):
			ends++
		case line == "overlap":
			t.Fatalf("terminal action ran concurrently: %v", lines)
		}
	}
	if starts != 2 || ends != 2 {
		t.Fatalf("3 events must run once and补跑 at most once, got %v", lines)
	}
	waitTerminalCalls(t, m, user, "termqueue", 1)
}

// TestPluginSettingsChangedKeys 设置的是哪个插件的哪些键，input 原样带上。
func TestPluginSettingsChangedKeys(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	user := "termsettingskeys"
	seedActionPlugin(t, st, user, "alpha", `{"apiVersion":"3","on":[{"event":"plugin.settings.changed","action":"echo"}]}`, "", "echo")
	bindTestBot(t, st, user, "rt-key00000000001", "linux")
	m := newTerminalEventModule(t, st, user, desktop.TerminalView{ID: "rt-key00000000001", Label: "linux", Online: true, WorkspaceOk: true})
	m.PluginSettingsChanged(user, user, "alpha", []string{"A", "B"})
	calls := waitTerminalCalls(t, m, user, "alpha", 1)
	keys, _ := field(echoedTerminalRequest(t, calls[0]), "input", "keys").([]any)
	if len(keys) != 2 || keys[0] != "A" || keys[1] != "B" {
		t.Fatalf("keys=%v", keys)
	}
}

// TestSettingsSaveEmitsTerminalEvent 保存设置成功后投递 plugin.settings.changed；保存别的插件不触发。
func TestSettingsSaveEmitsTerminalEvent(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	user := "termsettinghttp"
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".codex-plugin", "plugin.json"),
		`{"name":"setdemo","version":"1.0.0","autoai":{"apiVersion":"3","runtime":{"actions":{
			"save":{"command":{"default":["python3","scripts/save.py"]}},
			"echo":{"command":{"default":["python3","scripts/echo.py"]}}}}}}`, 0o644)
	writeFile(t, filepath.Join(root, "ui.json"),
		`{"apiVersion":"3","env":{"schema":"./env.schema.json"},"settings":{"keys":["DEMO_KEY"],"action":"save"},"on":[{"event":"plugin.settings.changed","action":"echo"}]}`, 0o644)
	writeFile(t, filepath.Join(root, "env.schema.json"), `{"type":"object","properties":{"DEMO_KEY":{"type":"string"}}}`, 0o644)
	writeFile(t, filepath.Join(root, "scripts", "save.py"), `import json, sys
values = json.loads(sys.stdin.readline())["input"]["values"]
print(json.dumps({"v": 1, "result": {}, "envPatch": {"user": values}}))
`, 0o644)
	writeFile(t, filepath.Join(root, "scripts", "echo.py"), echoActionScript, 0o644)
	seedRelease(t, st, user, "setdemo", root)
	terminal := "rt-set00000000001"
	bindTestBot(t, st, user, terminal, "linux")
	m := newTerminalEventModule(t, st, user, desktop.TerminalView{ID: terminal, Label: "linux", Online: true, WorkspaceOk: true})

	mux := http.NewServeMux()
	if err := m.RegisterRoutes(mux); err != nil {
		t.Fatal(err)
	}
	token := auth.CreateWebSessionWithProvider(user, "")
	req := httptest.NewRequest(http.MethodPut, "/api/user/env/setdemo?bot="+user+"&terminal="+terminal,
		strings.NewReader(`{"env":{"DEMO_KEY":"v1"}}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "ws_auth", Value: token})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status=%d body=%s", rec.Code, rec.Body.String())
	}

	calls := waitTerminalCalls(t, m, user, "setdemo", 1)
	callReq := echoedTerminalRequest(t, calls[0])
	keys, _ := field(callReq, "input", "keys").([]any)
	if len(keys) != 1 || keys[0] != "DEMO_KEY" {
		t.Fatalf("input.keys=%v", field(callReq, "input", "keys"))
	}
	if field(callReq, "terminal", "id") != terminal || field(callReq, "env", "WS_WORKSPACE_DEVICE") != terminal {
		t.Fatalf("settings event must target the saved terminal: %v", callReq)
	}
}
