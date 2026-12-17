package runtimepkg

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/testdb"
)

func TestWithActionGatewayEnvAlwaysInjectsUserToken(t *testing.T) {
	m := &Module{ctx: &app.AppContext{Config: config.Config{}}}
	// GuestHTTPOrigin empty is fine; token + session still injected.
	out := m.withActionGatewayEnv("alice", "sess-1", map[string]string{"KEEP": "1"})
	if out["KEEP"] != "1" {
		t.Fatalf("KEEP=%q", out["KEEP"])
	}
	if out["AUTOAI_USER_ID"] != "alice" {
		t.Fatalf("user=%q", out["AUTOAI_USER_ID"])
	}
	if out["AUTOAI_SESSION_ID"] != "sess-1" {
		t.Fatalf("session=%q", out["AUTOAI_SESSION_ID"])
	}
	if strings.TrimSpace(out["AUTOAI_USER_TOKEN"]) == "" {
		t.Fatal("expected AUTOAI_USER_TOKEN with session")
	}
}

func TestSessionFormCallID(t *testing.T) {
	if got := sessionFormCallID("decide", "form_answer", map[string]any{"callId": " c1 "}); got != "c1" {
		t.Fatalf("form_answer=%q", got)
	}
	if got := sessionFormCallID("decide", "drop", map[string]any{"callId": "c2"}); got != "c2" {
		t.Fatalf("drop=%q", got)
	}
	if got := sessionFormCallID("decide", "decide", map[string]any{"callId": "c3"}); got != "" {
		t.Fatalf("panel decide=%q", got)
	}
	if got := sessionFormCallID("decide", "form_answer", map[string]any{}); got != "" {
		t.Fatalf("missing callId=%q", got)
	}
	if got := sessionFormCallID("files", "form_answer", map[string]any{"callId": "c4"}); got != "" {
		t.Fatalf("other plugin=%q", got)
	}
}

// echoActionScript 测试用动作：按 input.mode 给出各种协议结果；正常路径把请求原样放进 result。
const echoActionScript = `import json, sys, time
req = json.loads(sys.stdin.readline())
inp = req["input"]
mode = inp.get("mode", "echo")
if mode == "sleep":
    time.sleep(30)
if mode == "crash":
    sys.stderr.write("boom\n")
    sys.exit(3)
if mode == "garbage":
    print("not an envelope")
    sys.exit(0)
if mode == "error":
    print(json.dumps({"v": 1, "error": {"code": "E_DEMO", "message": "demo failed"}}))
    sys.exit(0)
sys.stderr.write(json.dumps({"progress": "step 1"}) + "\n")
sys.stderr.write("plain log\n")
sys.stderr.flush()
print("stdout noise")
out = {"v": 1, "result": {"request": req}}
if "envPatch" in inp:
    out["envPatch"] = inp["envPatch"]
print(json.dumps(out))
`

// seedActionPlugin 装一个插件克隆：每个动作都执行 echoActionScript；slow 动作超时 500ms。
// envProps 非空时写 env.schema.json（properties 即 envProps），ui 里以 "env":{"schema":"./env.schema.json"} 引用。
func seedActionPlugin(t *testing.T, st *store.Store, user, name, ui, envProps string, actions ...string) {
	t.Helper()
	root := t.TempDir()
	decl := map[string]any{}
	for _, id := range actions {
		action := map[string]any{"command": map[string]any{"default": []string{"python3", "scripts/echo.py"}}}
		if id == "slow" {
			action["timeoutMs"] = 500
		}
		decl[id] = action
	}
	manifest, _ := json.Marshal(map[string]any{
		"name": name, "version": "2.0.0",
		"autoai": map[string]any{"apiVersion": "3", "runtime": map[string]any{"actions": decl}},
	})
	writeFile(t, filepath.Join(root, ".codex-plugin", "plugin.json"), string(manifest), 0o644)
	writeFile(t, filepath.Join(root, "ui.json"), ui, 0o644)
	writeFile(t, filepath.Join(root, "scripts", "echo.py"), echoActionScript, 0o644)
	if envProps != "" {
		writeFile(t, filepath.Join(root, "env.schema.json"), `{"type":"object","properties":`+envProps+`}`, 0o644)
	}
	seedRelease(t, st, user, name, root)
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// ensureTestSession 与真实会话同一入口建会话（归属 + 默认执行目标）。
func ensureTestSession(t *testing.T, st *store.Store, user, sessionID string) {
	t.Helper()
	if err := st.EnsureSessionOverrideEnv(context.Background(), user, sessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertBotID(context.Background(), user, user, "助手"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.BindBotSession(context.Background(), user, user, sessionID); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSessionBotID(context.Background(), user, sessionID, user); err != nil {
		t.Fatal(err)
	}
}

// envRecorder 记录会话环境广播。
type envRecorder struct {
	scriptSessionRuntime
	mu      sync.Mutex
	changed []map[string]string
}

func (r *envRecorder) BroadcastEnvChanged(_, _ string, changed map[string]string) {
	r.mu.Lock()
	r.changed = append(r.changed, changed)
	r.mu.Unlock()
}

func newActionModule(t *testing.T, st *store.Store, user string, rt app.RuntimeManager) *Module {
	t.Helper()
	m := newTestModule(newTestScriptDesktop(user))
	if err := m.Init(&app.AppContext{Store: st, Runtime: rt, Config: config.Config{AgentsRoot: testAgentsRoot, HTTPOrigin: "http://gw.test"}}); err != nil {
		t.Fatal(err)
	}
	m.kernel = kernel.New(m.ctx.Store, m.ctx.Store, testTerminals{}, config.Model{})
	return m
}

func echoedRequest(t *testing.T, res PluginActionResult) map[string]any {
	t.Helper()
	if res.Err != "" {
		t.Fatalf("action err=%q", res.Err)
	}
	req, ok := res.Data["request"].(map[string]any)
	if !ok {
		t.Fatalf("result=%#v", res.Data)
	}
	return req
}

func field(m any, path ...string) any {
	for _, key := range path {
		obj, _ := m.(map[string]any)
		m = obj[key]
	}
	return m
}

// TestExecutePluginActionRequest 锁住 stdin 请求：入参原样、会话目录为终端绝对路径、本插件可见的环境变量、终端信息；
// stderr 进度行回调，其余输出不进结果。
func TestExecutePluginActionRequest(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	user, sessionID := "actreq", freshSessionID("sess-actreq")
	ctx := context.Background()
	seedActionPlugin(t, st, user, "actdemo", envUI, `{"DEMO_KEY":{"type":"string"},"DEMO_REPOS":{"type":"array"}}`, "echo")
	seedActionPlugin(t, st, user, "peerdemo", envUI, `{"PEER_KEY":{"type":"string"},"PEER_TOKEN":{"type":"string","x-secret":true}}`, "echo")
	if err := st.PatchBotEnv(ctx, user, user, map[string]any{"DEMO_REPOS": []any{"a"}, "PEER_TOKEN": "peer-secret"}); err != nil {
		t.Fatal(err)
	}
	ensureTestSession(t, st, user, sessionID)
	if err := st.UpsertSessionOverrideEnv(ctx, user, sessionID, map[string]string{
		"CWD": "ecb", "DEMO_KEY": "k1", "PEER_KEY": "p1", "LLM_API_KEY": "llm-secret",
	}); err != nil {
		t.Fatal(err)
	}
	m := newActionModule(t, st, user, &runtimeStub{})

	var progress []string
	req := echoedRequest(t, m.ExecutePluginAction(ctx, user, PluginActionRequest{
		SessionID: sessionID, Plugin: "actdemo", Action: "echo",
		Input:    map[string]any{"n": float64(5), "list": []any{"a"}},
		Progress: func(chunk string) { progress = append(progress, chunk) },
	}))
	root := workspaceRoot(user)
	checks := map[string][2]any{
		"v":          {field(req, "v"), float64(1)},
		"action":     {field(req, "action"), "echo"},
		"input.n":    {field(req, "input", "n"), float64(5)},
		"session.id": {field(req, "session", "id"), sessionID},
		"cwd":        {field(req, "session", "cwd"), root + "/ecb"},
		"workspace":  {field(req, "session", "workspace"), root},
		"terminal":   {field(req, "terminal", "id"), "docker"},
		"os":         {field(req, "terminal", "os"), "linux"},
		"env.CWD":    {field(req, "env", "CWD"), "ecb"},
		"env.DEMO":   {field(req, "env", "DEMO_KEY"), "k1"},
		"env.REPOS":  {field(req, "env", "DEMO_REPOS"), `["a"]`},
		"env.origin": {field(req, "env", "AUTOAI_HTTP_ORIGIN"), "http://gw.test"},
		"env.sid":    {field(req, "env", "AUTOAI_SESSION_ID"), sessionID},
		"env.user":   {field(req, "env", "AUTOAI_USER_ID"), user},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Fatalf("%s=%v want %v (request=%v)", name, c[0], c[1], req)
		}
	}
	env, _ := req["env"].(map[string]any)
	for _, leaked := range []string{"PEER_KEY", "LLM_API_KEY"} {
		if _, ok := env[leaked]; ok {
			t.Fatalf("%s leaked into actdemo env: %v", leaked, env)
		}
	}
	if raw, _ := json.Marshal(req); strings.Contains(string(raw), "peer-secret") {
		t.Fatalf("peer secret leaked: %s", raw)
	}
	if _, ok := req["form"]; ok {
		t.Fatalf("action request must not carry form: %v", req)
	}
	if strings.Join(progress, "|") != "step 1" {
		t.Fatalf("progress=%v", progress)
	}
}

// envUI 引用 env.schema.json 的 ui.json。
const envUI = `{"apiVersion":"3","env":{"schema":"./env.schema.json"}}`

// TestExecutePluginActionPatches envPatch.user 以插件身份写用户级环境；envPatch.session 写会话环境并广播；越权写入整体拒绝。
func TestExecutePluginActionPatches(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	user, sessionID := "actpatch", freshSessionID("sess-actpatch")
	ctx := context.Background()
	seedActionPlugin(t, st, user, "actdemo", envUI, `{"DEMO_KEY":{"type":"string"},"DEMO_TOKEN":{"type":"string","x-secret":true},"KEEP":{"type":"string"}}`, "echo")
	if err := st.PatchBotEnv(ctx, user, user, map[string]any{"KEEP": "1"}); err != nil {
		t.Fatal(err)
	}
	ensureTestSession(t, st, user, sessionID)
	rec := &envRecorder{}
	m := newActionModule(t, st, user, rec)

	res := m.ExecutePluginAction(ctx, user, PluginActionRequest{
		SessionID: sessionID, Plugin: "actdemo", Action: "echo",
		Input: map[string]any{"envPatch": map[string]any{
			"user":    map[string]any{"DEMO_TOKEN": "t"},
			"session": map[string]any{"DEMO_KEY": "k2", "CWD": "other"},
		}},
	})
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	if len(res.Data) != 1 {
		t.Fatalf("result must be exactly the envelope result: %v", res.Data)
	}
	saved, err := st.GetBotEnv(ctx, user, user)
	if err != nil {
		t.Fatal(err)
	}
	if saved["KEEP"] != "1" || saved["DEMO_TOKEN"] != "t" {
		t.Fatalf("user env=%v", saved)
	}
	env, err := st.GetSessionOverrideEnv(ctx, user, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if env["DEMO_KEY"] != "k2" || env["CWD"] != "other" {
		t.Fatalf("session env=%v", env)
	}
	if len(rec.changed) != 1 || rec.changed[0]["DEMO_KEY"] != "k2" || rec.changed[0]["CWD"] != "other" {
		t.Fatalf("broadcast=%v", rec.changed)
	}

	res = m.ExecutePluginAction(ctx, user, PluginActionRequest{
		SessionID: sessionID, Plugin: "actdemo", Action: "echo",
		Input: map[string]any{"envPatch": map[string]any{"session": map[string]any{"DEMO_KEY": "k3", "WS_PERMISSION_MODE": "yolo"}}},
	})
	if !strings.Contains(res.Err, "WS_PERMISSION_MODE") {
		t.Fatalf("user-only key must be rejected, err=%q", res.Err)
	}
	if env, _ := st.GetSessionOverrideEnv(ctx, user, sessionID); env["DEMO_KEY"] != "k2" {
		t.Fatalf("rejected patch must not apply: %v", env)
	}

	res = m.ExecutePluginAction(ctx, user, PluginActionRequest{
		SessionID: sessionID, Plugin: "actdemo", Action: "echo",
		Input: map[string]any{"envPatch": map[string]any{"user": map[string]any{"OTHER_KEY": "x"}}},
	})
	if !strings.Contains(res.Err, "OTHER_KEY") {
		t.Fatalf("undeclared user key must be rejected, err=%q", res.Err)
	}

	res = m.ExecutePluginAction(ctx, user, PluginActionRequest{
		Terminal: "docker", BotID: user, Plugin: "actdemo", Action: "echo",
		Input: map[string]any{"envPatch": map[string]any{"session": map[string]any{"DEMO_KEY": "k4"}}},
	})
	if !strings.Contains(res.Err, "envPatch.session") {
		t.Fatalf("envPatch.session outside a session must fail, err=%q", res.Err)
	}
}

// TestExecutePluginActionFailures 信封 error、非零退出、无信封、超时都以错误返回，并带上可读原因。
func TestExecutePluginActionFailures(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	user := "actfail"
	seedActionPlugin(t, st, user, "actdemo", `{"apiVersion":"3"}`, "", "echo", "slow")
	m := newActionModule(t, st, user, &runtimeStub{})
	run := func(action, mode string) string {
		return m.ExecutePluginAction(context.Background(), user, PluginActionRequest{
			Terminal: "docker", BotID: user, Plugin: "actdemo", Action: action, Input: map[string]any{"mode": mode},
		}).Err
	}
	for mode, want := range map[string][]string{
		"error":   {"E_DEMO", "demo failed"},
		"crash":   {"exit status 3", "boom"},
		"garbage": {"信封"},
	} {
		got := run("echo", mode)
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Fatalf("mode=%s err=%q want %q", mode, got, w)
			}
		}
	}
	start := time.Now()
	if got := run("slow", "sleep"); !strings.Contains(got, "超时") {
		t.Fatalf("slow err=%q", got)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timeout must kill the process, took %s", elapsed)
	}
	for _, req := range []PluginActionRequest{
		{Terminal: "docker", BotID: user, Plugin: "actdemo", Action: "missing"},
		{Terminal: "docker", BotID: user, Plugin: "nonexistent", Action: "echo"},
		{Plugin: "actdemo", Action: "echo"},
	} {
		if res := m.ExecutePluginAction(context.Background(), user, req); res.Err == "" {
			t.Fatalf("req=%+v must fail, data=%v", req, res.Data)
		}
	}
}

// TestExecutePluginActionCaller 调用方插件须声明 host.plugins 或调用自己的动作。
func TestExecutePluginActionCaller(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	user := "actcaller"
	seedActionPlugin(t, st, user, "actdemo", `{"apiVersion":"3"}`, "", "echo")
	seedOutboundPlugin(t, st, user, "peer", `{}`)
	m := newActionModule(t, st, user, &runtimeStub{})
	for caller, ok := range map[string]bool{"": true, "actdemo": true, "peer": false, "ghost": false} {
		res := m.ExecutePluginAction(context.Background(), user, PluginActionRequest{
			Terminal: "docker", BotID: user, Caller: caller, Plugin: "actdemo", Action: "echo",
		})
		if (res.Err == "") != ok {
			t.Fatalf("caller=%q err=%q want ok=%v", caller, res.Err, ok)
		}
	}
}

// scriptSessionRuntime 在 runtimeStub 上补齐 SessionContext。
type scriptSessionRuntime struct {
	runtimeStub
}

func (s *scriptSessionRuntime) SessionContext(sessionID string) (app.SessionAttachResult, bool) {
	if strings.TrimSpace(s.sessionID) == "" || strings.TrimSpace(s.userID) == "" || strings.TrimSpace(sessionID) != s.sessionID {
		return app.SessionAttachResult{}, false
	}
	return app.SessionAttachResult{SessionID: s.sessionID, UserID: s.userID}, true
}

func asString(value any) string {
	text, _ := value.(string)
	return text
}

// freshSessionID 每次运行一个新会话，测试库里旧运行留下的会话环境不影响差异与广播断言。
func freshSessionID(prefix string) string {
	return prefix + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
}
