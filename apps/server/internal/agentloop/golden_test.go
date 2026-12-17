package agentloop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/runner"
)

// 黄金用例锁住 loop 对外行为：出站事件序列（前端 / 落库 / ACP 都吃这一份）与发给模型的请求。
// 重构后 `go test ./internal/agentloop -run TestGolden` 必须零差异；有意改行为时用
// `go test ./internal/agentloop -run TestGolden -update-golden` 重写 testdata/golden 并在提交里说明。
var updateGolden = flag.Bool("update-golden", false, "rewrite testdata/golden/*.json")

// scriptStep 是一次主请求的脚本化响应。
type scriptStep struct {
	events []llm.StreamEvent
	// hold 发完 events 后阻塞到请求 ctx 结束（配合 turn.cancelOn 模拟用户中断）。
	hold bool
	// panic 在 Stream 调用内同步 panic。
	panic bool
}

// scriptStreamer 按顺序回放主请求脚本；摘要请求（无 system、无工具）走 compactSteps，缺省回固定摘要。
type scriptStreamer struct {
	mu           sync.Mutex
	steps        []scriptStep
	compactSteps []scriptStep
	requests     []llm.StreamRequest
}

func isCompactRequest(req llm.StreamRequest) bool {
	return req.System == "" && len(req.Tools) == 0
}

func (f *scriptStreamer) Stream(ctx context.Context, req llm.StreamRequest) (<-chan llm.StreamEvent, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	var step scriptStep
	switch {
	case isCompactRequest(req) && len(f.compactSteps) > 0:
		step, f.compactSteps = f.compactSteps[0], f.compactSteps[1:]
	case isCompactRequest(req):
		step = scriptStep{events: []llm.StreamEvent{
			{Kind: "text_delta", Text: "<analysis>ok</analysis>\n<summary>compacted summary</summary>"},
			{Kind: "stop", StopReason: "end_turn"},
		}}
	case len(f.steps) > 0:
		step, f.steps = f.steps[0], f.steps[1:]
	default:
		step = scriptStep{events: []llm.StreamEvent{{Kind: "text_delta", Text: "unscripted"}, {Kind: "stop", StopReason: "end_turn"}}}
	}
	f.mu.Unlock()
	if step.panic {
		panic("script panic")
	}
	ch := make(chan llm.StreamEvent)
	go func() {
		defer close(ch)
		for _, ev := range step.events {
			select {
			case ch <- ev:
			case <-ctx.Done():
				return
			}
		}
		if step.hold {
			<-ctx.Done()
		}
	}()
	return ch, nil
}

func (f *scriptStreamer) takeRequests() []llm.StreamRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.requests
	f.requests = nil
	return out
}

type goldenTurn struct {
	text  string
	steps []scriptStep
	// permission 收到 permission.request 时的应答（behavior / updatedInput）。
	permission map[string]any
	// cancelOn 某条 conversation.delta 的 data JSON 含该串时取消 turn。
	cancelOn string
}

type goldenScenario struct {
	name         string
	env          map[string]string
	files        map[string]string
	plugins      map[string]string
	history      []map[string]any
	compactSteps []scriptStep
	turns        []goldenTurn
}

// ---- 脚本积木 ----

func textStep(text string) scriptStep {
	return scriptStep{events: []llm.StreamEvent{{Kind: "text_delta", Text: text}, {Kind: "stop", StopReason: "end_turn"}}}
}

type toolUse struct {
	id, name string
	input    map[string]any
}

func toolStep(preface string, uses ...toolUse) scriptStep {
	var evs []llm.StreamEvent
	if preface != "" {
		evs = append(evs, llm.StreamEvent{Kind: "text_delta", Text: preface})
	}
	for _, u := range uses {
		raw, _ := json.Marshal(u.input)
		evs = append(evs,
			llm.StreamEvent{Kind: "tool_start", ToolID: u.id, ToolName: u.name},
			llm.StreamEvent{Kind: "tool_delta", PartialJSON: string(raw)},
			llm.StreamEvent{Kind: "tool_stop"},
		)
	}
	evs = append(evs, llm.StreamEvent{Kind: "stop", StopReason: "tool_use"})
	return scriptStep{events: evs}
}

func errStep(err error) scriptStep {
	return scriptStep{events: []llm.StreamEvent{{Kind: "error", Err: err}}}
}

func withUsage(step scriptStep, input int) scriptStep {
	evs := append([]llm.StreamEvent(nil), step.events...)
	last := evs[len(evs)-1]
	last.Usage = llm.Usage{InputTokens: input, OutputTokens: 10}
	evs[len(evs)-1] = last
	step.events = evs
	return step
}

const skillDeployBody = "---\nname: deploy\ndescription: 用于升级测试环境模块\n---\n# Deploy\nrun the upgrade script\n"

func goldenScenarios() []goldenScenario {
	files := map[string]string{"a.txt": "alpha\n", "b.txt": "beta\n"}
	return []goldenScenario{
		{name: "text_only", turns: []goldenTurn{{text: "hi", steps: []scriptStep{{events: []llm.StreamEvent{
			{Kind: "thinking_delta", Text: "think"},
			{Kind: "thinking_delta", Text: "ing"},
			{Kind: "text_delta", Text: "hel"},
			{Kind: "text_delta", Text: "lo\nworld"},
			{Kind: "stop", StopReason: "end_turn", Usage: llm.Usage{InputTokens: 100, OutputTokens: 5}},
		}}}}}},
		{name: "text_then_tool", files: files, turns: []goldenTurn{{text: "where am i", steps: []scriptStep{
			toolStep("let me look", toolUse{"tu1", "Bash", map[string]any{"command": "pwd"}}),
			textStep("you are in the workspace"),
		}}}},
		{name: "parallel_reads", files: files, turns: []goldenTurn{{text: "read both", steps: []scriptStep{
			toolStep("",
				toolUse{"tu1", "Read", map[string]any{"file_path": "a.txt"}},
				toolUse{"tu2", "Read", map[string]any{"file_path": "b.txt"}},
				toolUse{"tu3", "Glob", map[string]any{"pattern": "a*"}},
			),
			textStep("alpha and beta"),
		}}}},
		{name: "mixed_serial", files: files, turns: []goldenTurn{{text: "edit a", steps: []scriptStep{
			toolStep("",
				toolUse{"tu1", "Read", map[string]any{"file_path": "a.txt"}},
				toolUse{"tu2", "Edit", map[string]any{"file_path": "a.txt", "old_string": "alpha", "new_string": "ALPHA"}},
				toolUse{"tu3", "Read", map[string]any{"file_path": "a.txt"}},
			),
			textStep("edited"),
		}}}},
		{name: "tool_error", files: files, turns: []goldenTurn{{text: "break things", steps: []scriptStep{
			toolStep("",
				toolUse{"tu1", "Read", map[string]any{"file_path": "missing.txt"}},
				toolUse{"tu2", "NoSuchTool", map[string]any{}},
			),
			textStep("both failed"),
		}}}},
		{name: "max_tokens", turns: []goldenTurn{{text: "long answer", steps: []scriptStep{
			{events: []llm.StreamEvent{{Kind: "text_delta", Text: "partial"}, {Kind: "stop", StopReason: "max_tokens"}}},
			textStep(" continued"),
		}}}},
		{name: "empty_output", turns: []goldenTurn{{text: "say nothing", steps: []scriptStep{
			{events: []llm.StreamEvent{{Kind: "stop", StopReason: "end_turn"}}},
		}}}},
		{name: "ptl_recover", turns: []goldenTurn{
			{text: "first", steps: []scriptStep{textStep("one")}},
			{text: "second", steps: []scriptStep{errStep(llm.ErrPromptTooLong), textStep("after compact")}},
		}},
		{name: "ptl_fail", turns: []goldenTurn{
			{text: "first", steps: []scriptStep{textStep("one")}},
			{text: "second", steps: []scriptStep{errStep(llm.ErrPromptTooLong), errStep(llm.ErrPromptTooLong)}},
		}},
		{name: "rate_limited", turns: []goldenTurn{{text: "hi", steps: []scriptStep{errStep(llm.ErrRateLimited)}}}},
		{name: "model_error", turns: []goldenTurn{{text: "hi", steps: []scriptStep{errStep(errors.New("upstream 500"))}}}},
		{name: "cancel_mid_stream", turns: []goldenTurn{
			{text: "hi", cancelOn: "partial", steps: []scriptStep{{hold: true, events: []llm.StreamEvent{{Kind: "text_delta", Text: "partial"}}}}},
			{text: "again", steps: []scriptStep{textStep("fresh")}},
		}},
		{name: "cancel_during_tools", files: files, turns: []goldenTurn{
			{text: "hi", cancelOn: `"messageStage":"tool_call"`, steps: []scriptStep{
				toolStep("", toolUse{"tu1", "Bash", map[string]any{"command": "sleep 30"}}),
			}},
			{text: "again", steps: []scriptStep{textStep("fresh")}},
		}},
		{name: "panic", turns: []goldenTurn{{text: "hi", steps: []scriptStep{{panic: true}}}}},
		{name: "clear", turns: []goldenTurn{
			{text: "remember x", steps: []scriptStep{textStep("ok")}},
			{text: "/clear"},
			{text: "what was x", steps: []scriptStep{textStep("unknown")}},
		}},
		{name: "compact", files: files, turns: []goldenTurn{
			{text: "read a", steps: []scriptStep{
				toolStep("", toolUse{"tu1", "Read", map[string]any{"file_path": "a.txt"}}),
				textStep("alpha"),
			}},
			{text: "/compact keep file names", steps: []scriptStep{textStep("compacted ack")}},
			{text: "continue", steps: []scriptStep{textStep("continuing")}},
		}},
		{name: "compact_empty", turns: []goldenTurn{{text: "/compact"}}},
		{name: "slash_skill", plugins: map[string]string{"deploy": skillDeployBody}, turns: []goldenTurn{
			{text: "/deploy gateway", steps: []scriptStep{textStep("deploying")}},
		}},
		{name: "skill_tool_then_compact", plugins: map[string]string{"deploy": skillDeployBody}, turns: []goldenTurn{
			{text: "upgrade gateway", steps: []scriptStep{
				toolStep("", toolUse{"tu1", "Skill", map[string]any{"skill": "deploy"}}),
				textStep("loaded"),
			}},
			{text: "/compact", steps: []scriptStep{textStep("compacted ack")}},
			{text: "go on", steps: []scriptStep{textStep("going")}},
		}},
		{name: "resume_dangling", history: []map[string]any{
			{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "earlier"}}}},
			{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "text", "text": "running"},
				map[string]any{"type": "tool_use", "id": "old1", "name": "Bash", "input": map[string]any{"command": "sleep 100"}},
			}}},
		}, turns: []goldenTurn{{text: "new question", steps: []scriptStep{textStep("answer")}}}},
		{name: "auto_compact", files: files, env: map[string]string{"AGENTLOOP_CONTEXT_WINDOW": "40000"}, turns: []goldenTurn{{text: "read a", steps: []scriptStep{
			withUsage(toolStep("", toolUse{"tu1", "Read", map[string]any{"file_path": "a.txt"}}), 8000),
			textStep("alpha"),
		}}}},
		{name: "auto_compact_fail", files: files, env: map[string]string{"AGENTLOOP_CONTEXT_WINDOW": "40000"},
			compactSteps: []scriptStep{errStep(errors.New("summary down"))},
			turns: []goldenTurn{{text: "read a", steps: []scriptStep{
				withUsage(toolStep("", toolUse{"tu1", "Read", map[string]any{"file_path": "a.txt"}}), 8000),
				textStep("alpha"),
			}}}},
	}
}

func TestGolden(t *testing.T) {
	for _, sc := range goldenScenarios() {
		sc := sc
		t.Run(sc.name, func(t *testing.T) {
			got := runGoldenScenario(t, sc)
			path := filepath.Join("testdata", "golden", sc.name+".json")
			if *updateGolden {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("missing golden %s (run with -update-golden): %v", path, err)
			}
			if !bytes.Equal(want, got) {
				t.Fatalf("golden mismatch for %s\n%s", path, firstDiff(string(want), string(got)))
			}
		})
	}
}

func firstDiff(want, got string) string {
	wl := strings.Split(want, "\n")
	gl := strings.Split(got, "\n")
	for i := 0; i < len(wl) || i < len(gl); i++ {
		var w, g string
		if i < len(wl) {
			w = wl[i]
		}
		if i < len(gl) {
			g = gl[i]
		}
		if w != g {
			return "line " + itoa(i+1) + ":\n  want: " + w + "\n  got:  " + g
		}
	}
	return ""
}

func itoa(n int) string {
	raw, _ := json.Marshal(n)
	return string(raw)
}

func runGoldenScenario(t *testing.T, sc goldenScenario) []byte {
	t.Helper()
	isolateSkillEnv(t)
	t.Setenv("HOME", t.TempDir())
	ws := t.TempDir()
	for name, body := range sc.files {
		if err := os.WriteFile(filepath.Join(ws, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var snap runner.RuntimeConfigSnapshot
	if len(sc.plugins) > 0 {
		names := make([]string, 0, len(sc.plugins))
		for name, body := range sc.plugins {
			writeLoopPlugin(t, ws, name, body)
			names = append(names, name)
		}
		snap = bundleSnapshot(t, ws, names...)
	} else {
		snap = envSnapshot(map[string]string{})
	}
	snap.Spec.Env["CWD"] = ws
	snap.Spec.Env["WS_GIT_WORKTREE"] = ws
	for k, v := range sc.env {
		snap.Spec.Env[k] = v
	}
	snap.Messages = sc.history

	streamer := &scriptStreamer{compactSteps: sc.compactSteps}
	for _, turn := range sc.turns {
		streamer.steps = append(streamer.steps, turn.steps...)
	}
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-golden",
		UserID:    "u-golden",
		CWD:       ws,
		Desktop:   localDesk(ws),
		Snapshot:  snap,
		Streamer:  streamer,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	norm := newGoldenNormalizer(ws)
	out := map[string]any{"scenario": sc.name}
	turns := make([]any, 0, len(sc.turns))
	for _, turn := range sc.turns {
		ctx, cancel := context.WithCancel(context.Background())
		var events []map[string]any
		runErr := s.RunTurn(ctx, turn.text, func(ev Event) error {
			if ev.Type == "permission.request" && turn.permission != nil {
				answer := map[string]any{"requestId": ev.Data["requestId"]}
				for k, v := range turn.permission {
					answer[k] = v
				}
				defer s.RespondPermissionMap(answer)
			}
			if turn.cancelOn != "" && (ev.Type == "item.started" || ev.Type == "item.delta" || ev.Type == "item.completed" || ev.Type == "conversation.delta") && strings.Contains(toKey(ev.Data), turn.cancelOn) {
				defer cancel()
			}
			events = append(events, norm.event(ev))
			return nil
		})
		cancel()
		row := map[string]any{
			"input":    turn.text,
			"events":   collapseGoldenEvents(events),
			"requests": norm.requests(streamer.takeRequests()),
		}
		if runErr != nil {
			row["error"] = runErr.Error()
		}
		turns = append(turns, row)
	}
	out["turns"] = turns
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// ---- 归一化 ----

type goldenNormalizer struct {
	ws         string
	wsReal     string
	turnIDs    map[string]string
	lastSystem string
}

var (
	goldenDateRe = regexp.MustCompile(`Today: \d{4}-\d{2}-\d{2}`)
	goldenTmpRe  = regexp.MustCompile(`/tmp/[A-Za-z0-9_./-]+`)
	goldenUUIDRe = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	// 登录 shell 读本机 profile 的报错随机器变化。
	goldenProfileRe = regexp.MustCompile(`\n*[^\n]*\.profile: line \d+:[^\n]*`)
)

func newGoldenNormalizer(ws string) *goldenNormalizer {
	real, _ := filepath.EvalSymlinks(ws)
	return &goldenNormalizer{ws: ws, wsReal: real, turnIDs: map[string]string{}}
}

func (n *goldenNormalizer) text(s string) string {
	s = goldenProfileRe.ReplaceAllString(s, "")
	// macOS 上 /tmp 是 /private/tmp 的符号链接，工具输出可能带解析后的真实路径；先替换更长的真实路径。
	if n.wsReal != "" && n.wsReal != n.ws {
		s = strings.ReplaceAll(s, n.wsReal, "$WS")
	}
	s = strings.ReplaceAll(s, n.ws, "$WS")
	s = goldenDateRe.ReplaceAllString(s, "Today: $$DATE")
	s = goldenTmpRe.ReplaceAllString(s, "$$TMP")
	s = goldenUUIDRe.ReplaceAllString(s, "$$UUID")
	return s
}

// value 深拷贝 JSON 值：去掉随时间 / 随机变化的字段，路径与日期替换成占位。
func (n *goldenNormalizer) value(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, val := range x {
			switch k {
			case "uuid", "sessionUsage", "contextUsage", "timestamp", "roundId":
				continue
			case "startedAt":
				// 墙钟时刻随跑次变，只断言字段存在。
				out[k] = "$STARTED_AT"
				continue
			case "durationMs":
				out[k] = "$DURATION_MS"
				continue
			}
			nv := n.value(val)
			if isZeroJSON(nv) {
				continue
			}
			out[k] = nv
		}
		return out
	case []any:
		out := make([]any, 0, len(x))
		for _, item := range x {
			out = append(out, n.value(item))
		}
		return out
	case string:
		return n.text(x)
	default:
		return x
	}
}

func isZeroJSON(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case bool:
		return !x
	case float64:
		return x == 0
	case map[string]any:
		return len(x) == 0
	case []any:
		return len(x) == 0
	}
	return false
}

func toJSONValue(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return map[string]any{"marshalError": err.Error()}
	}
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}

func (n *goldenNormalizer) event(ev Event) map[string]any {
	turn := n.turnIDs[ev.TurnID]
	if turn == "" && ev.TurnID != "" {
		turn = "t" + itoa(len(n.turnIDs)+1)
		n.turnIDs[ev.TurnID] = turn
	}
	data, _ := n.value(toJSONValue(ev.Data)).(map[string]any)
	if data != nil && data["index"] == nil && (ev.Type == "item.started" || ev.Type == "item.delta" || ev.Type == "item.completed") {
		data["index"] = 0
	}
	return map[string]any{"type": ev.Type, "kind": ev.Kind, "turn": turn, "run": ev.RunID, "data": data}
}

// collapseGoldenEvents 只保留语义：同一下标的连续 item.delta 折掉，保留 started/completed；
// 连续相同阶段的 turn.progress 折成一条。
func collapseGoldenEvents(events []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(events))
	for _, ev := range events {
		if len(out) > 0 {
			prev := out[len(out)-1]
			if ev["type"] == "item.delta" {
				pd, _ := prev["data"].(map[string]any)
				cd, _ := ev["data"].(map[string]any)
				if (prev["type"] == "item.started" || prev["type"] == "item.delta") && toKey(pd["index"]) == toKey(cd["index"]) {
					if prev["type"] == "item.delta" {
						prev["data"] = cd
					}
					continue
				}
			}
			if ev["type"] == "item.completed" && (prev["type"] == "item.started" || prev["type"] == "item.delta") {
				pd, _ := prev["data"].(map[string]any)
				cd, _ := ev["data"].(map[string]any)
				if toKey(pd["index"]) == toKey(cd["index"]) {
					if prev["type"] == "item.delta" {
						out = out[:len(out)-1]
					}
					// started 保留，再追加 completed
				}
			}
			if ev["type"] == "turn.progress" && prev["type"] == "turn.progress" && toKey(prev["data"]) == toKey(ev["data"]) {
				continue
			}
		}
		out = append(out, ev)
	}
	return out
}

func toKey(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func (n *goldenNormalizer) requests(reqs []llm.StreamRequest) []any {
	out := make([]any, 0, len(reqs))
	for _, req := range reqs {
		row := map[string]any{"maxTokens": req.MaxTokens}
		if isCompactRequest(req) {
			row["kind"] = "compact"
		} else {
			row["kind"] = "main"
			system := n.text(strings.Replace(req.System, defaultSystemPrompt, "$DEFAULT_PROMPT", 1))
			if system == n.lastSystem {
				row["system"] = "<same>"
			} else {
				row["system"] = system
				n.lastSystem = system
			}
			names := make([]string, 0, len(req.Tools))
			for _, tool := range req.Tools {
				names = append(names, tool.Name)
			}
			row["tools"] = strings.Join(names, ",")
		}
		msgs := make([]any, 0, len(req.Messages))
		for _, m := range req.Messages {
			msgs = append(msgs, n.value(toJSONValue(m)))
		}
		row["messages"] = msgs
		out = append(out, row)
	}
	return out
}
