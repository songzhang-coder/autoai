package agentloop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/agentloop/mcp"
	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/runner"
)

// killRecorder 在本机工作空间上记录 KillTagged 调用。
type killRecorder struct {
	desktop.Desktop
	mu    sync.Mutex
	kills []string
}

func (k *killRecorder) KillTagged(key, value string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.kills = append(k.kills, key+"="+value)
	return nil
}

func (k *killRecorder) count() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.kills)
}

// TestOpenCWDSources A1：CWD 依次取 OpenOptions.CWD、运行时 env 的 CWD、OperDir、进程当前目录，写成工作区相对路径。
func TestOpenCWDSources(t *testing.T) {
	ws := t.TempDir()
	for _, name := range []string{"opt", "env", "oper"} {
		if err := os.Mkdir(filepath.Join(ws, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	open := func(t *testing.T, opt OpenOptions) string {
		t.Helper()
		opt.SessionID = "s-cwd"
		opt.Streamer = &fakeStreamer{}
		s, err := Open(context.Background(), opt)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		return s.config().cwd
	}
	env := map[string]string{"CWD": filepath.Join(ws, "env")}
	cases := []struct {
		name string
		opt  OpenOptions
		want string
	}{
		{"options", OpenOptions{CWD: filepath.Join(ws, "opt"), OperDir: filepath.Join(ws, "oper"), Snapshot: envSnapshot(env)}, "opt"},
		{"env", OpenOptions{OperDir: filepath.Join(ws, "oper"), Snapshot: envSnapshot(env)}, "env"},
		{"operDir", OpenOptions{OperDir: filepath.Join(ws, "oper"), Snapshot: envSnapshot(map[string]string{})}, "oper"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.opt.Desktop = localDesk(ws)
			if got := open(t, tc.opt); got != tc.want {
				t.Fatalf("cwd=%q want %q", got, tc.want)
			}
		})
	}
	t.Run("processDir", func(t *testing.T) {
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		want := wd
		if rel, err := desktop.NormalizeWorkspaceRel(wd); err == nil {
			want = rel
		}
		if got := open(t, OpenOptions{Snapshot: runner.RuntimeConfigSnapshot{}}); got != want {
			t.Fatalf("cwd=%q want %q", got, want)
		}
	})
}

// TestOpenFailsWhenHostMCPDown autoai-host URL 非空但连不上时 Open 失败（禁止无 Emit 静默开跑）。
func TestOpenFailsWhenHostMCPDown(t *testing.T) {
	ws := t.TempDir()
	snap := envSnapshot(map[string]string{
		"AUTOAI_HTTP_ORIGIN":          "http://127.0.0.1:1",
		"AUTOAI_LOOPBACK_HTTP_ORIGIN": "http://127.0.0.1:1",
	})
	snap.Spec.MCP = []mcp.ServerConfig{{Name: "inbox", Type: "http", URL: "http://127.0.0.1:1/mcp"}}
	_, err := Open(context.Background(), OpenOptions{
		SessionID: "s-mcp-down",
		CWD:       ws,
		Desktop:   localDesk(ws),
		Snapshot:  snap,
		Streamer:  &fakeStreamer{},
	})
	if err == nil {
		t.Fatal("open must fail when autoai-host is unreachable")
	}
	if !strings.Contains(err.Error(), "autoai-host") && !strings.Contains(err.Error(), "mcp boot") {
		t.Fatalf("want host mcp boot error, got %v", err)
	}
}

// TestOpenWithHostMCPStub 平台 MCP 可用时会话带 Emit。
func TestOpenWithHostMCPStub(t *testing.T) {
	ws := t.TempDir()
	stub := startHostMCPStub(t)
	snap := envSnapshot(map[string]string{
		"AUTOAI_HTTP_ORIGIN":          stub.URL,
		"AUTOAI_LOOPBACK_HTTP_ORIGIN": stub.URL,
	})
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-mcp-ok",
		CWD:       ws,
		Desktop:   localDesk(ws),
		Snapshot:  snap,
		Streamer:  &fakeStreamer{},
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer s.Close()
	if tools.Find(s.config().tools, "Emit") == nil {
		t.Fatal("Emit missing after host MCP boot")
	}
}

// TestCloseAndCancelKillSessionProcs A5/A6：Cancel 与 Close 都按 AUTOAI_SESSION_ID 清会话残留进程，Close 后会话不再存活。
func TestCloseAndCancelKillSessionProcs(t *testing.T) {
	ws := t.TempDir()
	desk := &killRecorder{Desktop: localDesk(ws)}
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-kill",
		CWD:       ws,
		Desktop:   desk,
		Snapshot:  envSnapshot(map[string]string{}),
		Streamer:  &fakeStreamer{},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.Cancel()
	s.Close()
	if s.Alive() {
		t.Fatal("session must be closed")
	}
	want := []string{"AUTOAI_SESSION_ID=s-kill", "AUTOAI_SESSION_ID=s-kill"}
	if strings.Join(desk.kills, ",") != strings.Join(want, ",") {
		t.Fatalf("kills=%v want %v", desk.kills, want)
	}
	if err := s.RunTurn(context.Background(), "hi", func(Event) error { return nil }); err == nil {
		t.Fatal("RunTurn on closed session must fail")
	}
}

// TestAutoCompactStopsAfterConsecutiveFailures F7：自动压缩连续失败 3 次后不再发摘要请求；强制压缩照常执行，成功后计数归零。
func TestAutoCompactStopsAfterConsecutiveFailures(t *testing.T) {
	ws := t.TempDir()
	fail := errStep(errors.New("summary down"))
	streamer := &scriptStreamer{compactSteps: []scriptStep{fail, fail, fail, fail}}
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-compact-fail",
		CWD:       ws,
		Desktop:   localDesk(ws),
		Snapshot:  envSnapshot(map[string]string{"AGENTLOOP_CONTEXT_WINDOW": "40000"}),
		Streamer:  streamer,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.sink = func(Event) error { return nil }
	s.messages = []Message{newUserTextMessage("q"), newAssistantMessage([]Block{{Type: "text", Text: "a"}})}
	s.lastAPIInputTokens = 8000
	compactRequests := func() int {
		n := 0
		for _, r := range streamer.takeRequests() {
			if isCompactRequest(r) {
				n++
			}
		}
		return n
	}
	for i := 1; i <= maxConsecutiveCompactFails; i++ {
		if err := s.applyCompactCycle(context.Background(), compactOpts{isAuto: true}); err == nil {
			t.Fatalf("attempt %d: want failure", i)
		}
		if got := compactRequests(); got != 1 {
			t.Fatalf("attempt %d: compact requests=%d want 1", i, got)
		}
	}
	if err := s.applyCompactCycle(context.Background(), compactOpts{isAuto: true}); err != nil {
		t.Fatalf("auto compact after limit must be skipped: %v", err)
	}
	if got := compactRequests(); got != 0 {
		t.Fatalf("auto compact after limit sent %d requests", got)
	}
	if err := s.applyCompactCycle(context.Background(), compactOpts{force: true}); err == nil {
		t.Fatal("forced compact must still run (and fail with the scripted error)")
	}
	if got := compactRequests(); got != 1 {
		t.Fatalf("forced compact requests=%d want 1", got)
	}
	if err := s.applyCompactCycle(context.Background(), compactOpts{force: true}); err != nil {
		t.Fatal(err)
	}
	if s.compactFailures != 0 {
		t.Fatalf("compactFailures=%d want 0 after success", s.compactFailures)
	}
}

// TestFailedReasonText C7：failed 收尾的可见错误文案优先取 resultText，否则按原因映射。
func TestFailedReasonText(t *testing.T) {
	cases := []struct{ reason, result, want string }{
		// 可见文案与 Web 端 humanizeSessionError 一字不差，前端才能按文本去重避免重复气泡。
		{"model_error", "", "模型调用失败，请检查模型服务商配置与网络连通性后重试"},
		{"empty_output", "", "模型没有返回内容，请重试或换一个模型"},
		{"prompt_too_long", "", "上下文过长，请压缩会话或缩短输入后再试"},
		{"rate_limited", "", "模型请求过于频繁，请稍后再试"},
		{"max_turns", "", "已达最大工具轮次，未给出最终结论"},
		{"", "", "任务失败"},
		{"skill_load", "", "skill_load"},
		{"rate_limited", "upstream 429", "upstream 429"},
	}
	for _, tc := range cases {
		if got := failedReasonText(tc.reason, tc.result); got != tc.want {
			t.Fatalf("failedReasonText(%q,%q)=%q want %q", tc.reason, tc.result, got, tc.want)
		}
	}
}

// TestFailedTurnEmitsVisibleError C7：failed 收尾先写 subtype=error 的 system 消息，再发 idle 与 turn.terminal。
func TestFailedTurnEmitsVisibleError(t *testing.T) {
	ws := t.TempDir()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-failed",
		CWD:       ws,
		Desktop:   localDesk(ws),
		Snapshot:  envSnapshot(map[string]string{}),
		Streamer:  &scriptStreamer{steps: []scriptStep{{events: []llm.StreamEvent{{Kind: "stop", StopReason: "end_turn"}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var order []string
	_ = s.RunTurn(context.Background(), "say nothing", func(ev Event) error {
		switch {
		case ev.Type == "item.completed":
			if msg, _ := ev.Data["message"].(map[string]any); msg["subtype"] == "error" {
				order = append(order, "error:"+toKey(msg["content"]))
			}
		case ev.Type == "turn.progress" && ev.Data["phase"] == "idle":
			order = append(order, "idle")
		case ev.Type == "turn.terminal":
			order = append(order, "terminal:"+toKey(ev.Data["reason"]))
		}
		return nil
	})
	want := []string{`error:"模型没有返回内容，请重试或换一个模型"`, "idle", `terminal:"empty_output"`}
	if strings.Join(order, "|") != strings.Join(want, "|") {
		t.Fatalf("order=%v want %v", order, want)
	}
}

// TestAgentsMdEditableWithoutRead H2：注入提示词的 AGENTS.md 记为已读，模型可直接 Edit。
func TestAgentsMdEditableWithoutRead(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "AGENTS.md"), []byte("# Rules\nuse tabs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-agents",
		CWD:       ws,
		Desktop:   localDesk(ws),
		Snapshot:  envSnapshot(map[string]string{"CWD": ws}),
		Streamer: &scriptStreamer{steps: []scriptStep{
			toolStep("", toolUse{"tu1", "Edit", map[string]any{"file_path": "AGENTS.md", "old_string": "use tabs", "new_string": "use spaces"}}),
			textStep("edited"),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !strings.Contains(s.config().systemPrompt, "use tabs") {
		t.Fatal("AGENTS.md must be injected into the system prompt")
	}
	if err := s.RunTurn(context.Background(), "switch to spaces", func(Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(ws, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "use spaces") {
		t.Fatalf("AGENTS.md not edited: %q", raw)
	}
}

func TestMemoryEditableWithoutRead(t *testing.T) {
	ws := t.TempDir()
	mem := filepath.Join(ws, ".autoai", "bots", "b1", "MEMORY.md")
	if err := os.MkdirAll(filepath.Dir(mem), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mem, []byte("# Index\n- 偏好\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-mem",
		CWD:       ws,
		Desktop:   localDesk(ws),
		Snapshot:  envSnapshot(map[string]string{kernel.KeyMemory: mem}),
		Streamer: &scriptStreamer{steps: []scriptStep{
			toolStep("", toolUse{"tu1", "Edit", map[string]any{"file_path": mem, "old_string": "- 偏好", "new_string": "- 短回复"}}),
			textStep("edited"),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !strings.Contains(s.config().systemPrompt, "# Memory") || !strings.Contains(s.config().systemPrompt, "- 偏好") {
		t.Fatalf("memory missing:\n%s", s.config().systemPrompt)
	}
	if err := s.RunTurn(context.Background(), "remember short replies", func(Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(mem)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "- 短回复") {
		t.Fatalf("memory not edited: %q", raw)
	}
}

func TestMemorySurvivesCWDChange(t *testing.T) {
	ws := t.TempDir()
	repo := filepath.Join(ws, "ecb")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("repo rule"), 0o644); err != nil {
		t.Fatal(err)
	}
	mem := filepath.Join(ws, ".autoai", "bots", "b1", "MEMORY.md")
	if err := os.MkdirAll(filepath.Dir(mem), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mem, []byte("bot note"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-mem-cwd",
		CWD:       repo,
		OperDir:   ws,
		Desktop:   localDesk(ws),
		Snapshot:  envSnapshot(map[string]string{"CWD": "ecb", kernel.KeyMemory: mem}),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got := s.config().systemPrompt
	if !strings.Contains(got, "repo rule") {
		t.Fatalf("AGENTS.md missing:\n%s", got)
	}
	if !strings.Contains(got, "bot note") || !strings.Contains(got, mem) {
		t.Fatalf("memory missing after cwd change:\n%s", got)
	}
}

func TestMemoryCreatedOnWorkspace(t *testing.T) {
	ws := t.TempDir()
	bot := "bot-1"
	guest := kernel.MemoryPath(ws, bot)
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-mem-ws",
		UserID:    "u-mem",
		Desktop:   localDesk(ws),
		Snapshot:  envSnapshot(map[string]string{kernel.KeyMemory: guest}),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !strings.Contains(s.config().systemPrompt, kernel.MemoryTemplate) {
		t.Fatalf("workspace memory missing:\n%s", s.config().systemPrompt)
	}
	raw, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(kernel.MemoryRel(bot))))
	if err != nil || string(raw) != kernel.MemoryTemplate {
		t.Fatalf("workspace file=%q err=%v", raw, err)
	}
}

// TestSystemPromptRebuildsOnConfigChange H3：MCP 工具并入配置后，请求 tools schema 随之更新（系统提示不再重复短索引）。
func TestSystemPromptRebuildsOnConfigChange(t *testing.T) {
	ws := t.TempDir()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-prompt",
		CWD:       ws,
		Desktop:   localDesk(ws),
		Snapshot:  envSnapshot(map[string]string{"WS_PERMISSION_MODE": "default"}),
		Streamer:  &fakeStreamer{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if strings.Contains(s.config().systemPrompt, "\n- Bash: ") {
		t.Fatalf("system prompt must not duplicate tools index:\n%s", s.config().systemPrompt)
	}
	hasTool := func(name string) bool {
		for _, t := range s.config().llmTools() {
			if t.Name == name {
				return true
			}
		}
		return false
	}
	if !hasTool("Bash") || hasTool("mcp__inbox__search") {
		t.Fatalf("initial llm tools missing Bash or already has MCP: %+v", s.config().llmTools())
	}
	_ = s.updateConfig(func(c *runtimeConfig) error {
		c.tools = append(c.tools, tools.NewMCPTool(mcp.Tool{Server: "inbox", Name: "search", Description: "Search inbox.", ReadOnly: true}, false))
		return nil
	})
	if !hasTool("mcp__inbox__search") {
		t.Fatal("MCP tool must appear in llmTools schema")
	}
}
