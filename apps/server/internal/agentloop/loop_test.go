package agentloop

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/agentloop/mcp"
	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/agentloop/plugins/plugintest"
	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/runner"
)

type fakeStreamer struct {
	mu     sync.Mutex // 同一 fake 可能被并发的模型请求同时读取，保护 i
	events [][]llm.StreamEvent
	i      int
}

func (f *fakeStreamer) Stream(ctx context.Context, req llm.StreamRequest) (<-chan llm.StreamEvent, error) {
	_ = ctx
	ch := make(chan llm.StreamEvent, 8)
	go func() {
		defer close(ch)
		// 对齐 compactConversation：无 tools 且 MaxTokens=compactMaxOutputTokens 的摘要请求不消耗主 turn 事件。
		if len(req.Tools) == 0 && req.MaxTokens == compactMaxOutputTokens {
			ch <- llm.StreamEvent{Kind: "text_delta", Text: "<analysis>ok</analysis>\n<summary>compacted summary</summary>"}
			ch <- llm.StreamEvent{Kind: "stop", StopReason: "end_turn"}
			return
		}
		f.mu.Lock()
		var batch []llm.StreamEvent
		exhausted := f.i >= len(f.events)
		if !exhausted {
			batch = f.events[f.i]
			f.i++
		}
		f.mu.Unlock()
		if exhausted {
			ch <- llm.StreamEvent{Kind: "text_delta", Text: "done"}
			ch <- llm.StreamEvent{Kind: "stop", StopReason: "end_turn"}
			return
		}
		for _, ev := range batch {
			ch <- ev
		}
	}()
	return ch, nil
}

func TestRunTurnThinkingProgressIsThrottled(t *testing.T) {
	dir := t.TempDir()
	deltas := make([]llm.StreamEvent, 0, 40)
	for i := 0; i < 40; i++ {
		deltas = append(deltas, llm.StreamEvent{Kind: "thinking_delta", Text: "x"})
	}
	deltas = append(deltas, llm.StreamEvent{Kind: "stop", StopReason: "end_turn"})
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-think",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer:  &fakeStreamer{events: [][]llm.StreamEvent{deltas}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var thinkingProgress int
	err = s.RunTurn(context.Background(), "hi", func(ev Event) error {
		if ev.Type != "turn.progress" {
			return nil
		}
		if strings.TrimSpace(stringFromAny(ev.Data["phase"])) != "thinking" {
			return nil
		}
		thinkingProgress++
		if _, ok := ev.Data["text"]; ok {
			t.Fatal("thinking query.progress must not carry accumulated text")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if thinkingProgress != 1 {
		t.Fatalf("thinking progress count=%d want 1 (throttled, no full text)", thinkingProgress)
	}
}

func TestRunTurnTextOnly(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s1",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer: &fakeStreamer{events: [][]llm.StreamEvent{{
			{Kind: "text_delta", Text: "hello"},
			{Kind: "stop", StopReason: "end_turn"},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var types []string
	err = s.RunTurn(context.Background(), "hi", func(ev Event) error {
		types = append(types, ev.Type)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(types, ",")
	if !strings.Contains(joined, "item.started") || !strings.Contains(joined, "turn.terminal") {
		t.Fatalf("events=%v", types)
	}
}

func TestRunTurnToolThenText(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("hello world"), 0o644); err != nil {
		t.Fatal(err)
	}
	input, _ := json.Marshal(map[string]any{"file_path": "a.txt"})
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s2",
		CWD:       dir,
		Snapshot:  envSnapshot(map[string]string{"CWD": dir, "WS_GIT_WORKTREE": dir}),
		Streamer: &fakeStreamer{events: [][]llm.StreamEvent{
			{
				{Kind: "tool_start", ToolID: "tu1", ToolName: "Read"},
				{Kind: "tool_delta", PartialJSON: string(input)},
				{Kind: "tool_stop"},
				{Kind: "stop", StopReason: "tool_use"},
			},
			{
				{Kind: "text_delta", Text: "file contains hello"},
				{Kind: "stop", StopReason: "end_turn"},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	err = s.RunTurn(context.Background(), "read a.txt", func(Event) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, msg := range s.messages {
		if strings.Contains(msg.SummaryText(), "hello world") || strings.Contains(msg.SummaryText(), "hello") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected tool result in messages, got %#v", s.messages)
	}
}

// recordingStreamer 记录每次主 turn 模型请求的末条用户文本，供 steer 断言。
type recordingStreamer struct {
	fakeStreamer
	userTexts []string
}

func (f *recordingStreamer) Stream(ctx context.Context, req llm.StreamRequest) (<-chan llm.StreamEvent, error) {
	if !(len(req.Tools) == 0 && req.MaxTokens == compactMaxOutputTokens) {
		lastUser := ""
		for _, m := range req.Messages {
			if m.Role != "user" {
				continue
			}
			var b strings.Builder
			for _, block := range m.Content {
				b.WriteString(block.Text)
				b.WriteString(block.Content)
			}
			lastUser = b.String()
		}
		f.userTexts = append(f.userTexts, lastUser)
	}
	return f.fakeStreamer.Stream(ctx, req)
}

func TestRunTurnSteerInjectsBeforeNextModelCall(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	input, _ := json.Marshal(map[string]any{"file_path": "a.txt"})
	streamer := &recordingStreamer{fakeStreamer: fakeStreamer{events: [][]llm.StreamEvent{
		{
			{Kind: "tool_start", ToolID: "tu1", ToolName: "Read"},
			{Kind: "tool_delta", PartialJSON: string(input)},
			{Kind: "tool_stop"},
			{Kind: "stop", StopReason: "tool_use"},
		},
		{
			{Kind: "text_delta", Text: "switched to bcrypt"},
			{Kind: "stop", StopReason: "end_turn"},
		},
	}}}
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-steer",
		CWD:       dir,
		Snapshot:  envSnapshot(map[string]string{"CWD": dir, "WS_GIT_WORKTREE": dir}),
		Streamer:  streamer,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	steered := false
	err = s.RunTurn(context.Background(), "use argon2", func(ev Event) error {
		if steered {
			return nil
		}
		if (ev.Type == "item.started" || ev.Type == "item.completed") && ev.Data["itemKind"] == "tool_use" {
			steered = true
			if err := s.Steer("改用 bcrypt"); err != nil {
				t.Errorf("Steer: %v", err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !steered {
		t.Fatal("expected Steer during tool_call")
	}
	if len(streamer.userTexts) < 2 {
		t.Fatalf("model calls=%d, want >=2; texts=%v", len(streamer.userTexts), streamer.userTexts)
	}
	if !strings.Contains(streamer.userTexts[1], "改用 bcrypt") {
		t.Fatalf("second model call missing steer, texts=%v", streamer.userTexts)
	}
	foundBubble := false
	for _, msg := range s.messages {
		if strings.Contains(msg.SummaryText(), "改用 bcrypt") {
			foundBubble = true
			break
		}
	}
	if !foundBubble {
		t.Fatalf("steer bubble missing in messages: %#v", s.messages)
	}
}

// TestRunTurnSteerInterruptsSlowTool Steer 在工具执行中取消本批，立刻带纠正续模型。
func TestRunTurnSteerInterruptsSlowTool(t *testing.T) {
	dir := t.TempDir()
	input, _ := json.Marshal(map[string]any{"command": "sleep 30"})
	streamer := &recordingStreamer{fakeStreamer: fakeStreamer{events: [][]llm.StreamEvent{
		{
			{Kind: "tool_start", ToolID: "tu-sleep", ToolName: "Bash"},
			{Kind: "tool_delta", PartialJSON: string(input)},
			{Kind: "tool_stop"},
			{Kind: "stop", StopReason: "tool_use"},
		},
		{
			{Kind: "text_delta", Text: "switched"},
			{Kind: "stop", StopReason: "end_turn"},
		},
	}}}
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-steer-interrupt",
		CWD:       dir,
		Snapshot:  envSnapshot(map[string]string{"CWD": dir, "WS_GIT_WORKTREE": dir}),
		Streamer:  streamer,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	steered := false
	start := time.Now()
	err = s.RunTurn(context.Background(), "slow", func(ev Event) error {
		if steered {
			return nil
		}
		if ev.Type == "turn.progress" {
			phase, _ := ev.Data["phase"].(string)
			if phase == "executing_tools" {
				steered = true
				if err := s.Steer("改用 bcrypt"); err != nil {
					t.Errorf("Steer: %v", err)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !steered {
		t.Fatal("expected Steer during executing_tools")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("steer did not interrupt sleep: took %s", time.Since(start))
	}
	if len(streamer.userTexts) < 2 || !strings.Contains(streamer.userTexts[1], "改用 bcrypt") {
		t.Fatalf("second model call missing steer, texts=%v", streamer.userTexts)
	}
}

func TestSteerInactiveWithoutTurn(t *testing.T) {
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-steer-idle",
		CWD:       t.TempDir(),
		Snapshot:  envSnapshot(nil),
		Streamer:  &fakeStreamer{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Steer("hi"); !errors.Is(err, ErrSteerInactive) {
		t.Fatalf("err=%v, want ErrSteerInactive", err)
	}
}

func TestAbortHardClearsSteers(t *testing.T) {
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-steer-abort",
		CWD:       t.TempDir(),
		Snapshot:  envSnapshot(nil),
		Streamer: &fakeStreamer{events: [][]llm.StreamEvent{{
			{Kind: "text_delta", Text: "slow"},
			{Kind: "stop", StopReason: "end_turn"},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// 手工登记 cancel，模拟活跃 turn 上缓冲纠正后再 AbortHard。
	s.setCancel(func() {})
	if err := s.Steer("ignore me"); err != nil {
		t.Fatal(err)
	}
	s.AbortHard()
	if s.hasPendingSteers() {
		t.Fatal("steers should be cleared after AbortHard")
	}
}

func TestRunTurnEndsAfterToolsWithoutCallingModel(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	input, _ := json.Marshal(map[string]any{"file_path": "a.txt"})
	streamer := &fakeStreamer{events: [][]llm.StreamEvent{
		{
			{Kind: "tool_start", ToolID: "tu1", ToolName: "Read"},
			{Kind: "tool_delta", PartialJSON: string(input)},
			{Kind: "tool_stop"},
			{Kind: "stop", StopReason: "tool_use"},
		},
		{
			{Kind: "text_delta", Text: "should not run"},
			{Kind: "stop", StopReason: "end_turn"},
		},
	}}
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-ask-end",
		CWD:       dir,
		Snapshot:  envSnapshot(map[string]string{"CWD": dir, "WS_GIT_WORKTREE": dir}),
		Streamer:  streamer,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	status := ""
	err = s.RunTurn(context.Background(), "ask me", func(ev Event) error {
		if (ev.Type == "item.started" || ev.Type == "item.completed") && ev.Data["itemKind"] == "tool_use" {
			s.EndTurnAfterTools()
		}
		if ev.Type == "turn.terminal" {
			status, _ = ev.Data["status"].(string)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if streamer.i != 1 || status != "resolved" {
		t.Fatalf("model calls=%d status=%q; want 1 call and resolved", streamer.i, status)
	}
}

func TestRunTurnTextThenToolEmitsAssistantTextOnce(t *testing.T) {
	dir := t.TempDir()
	input, _ := json.Marshal(map[string]any{"command": "pwd"})
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-dup",
		CWD:       dir,
		Snapshot:  envSnapshot(map[string]string{"CWD": dir, "WS_GIT_WORKTREE": dir}),
		Streamer: &fakeStreamer{events: [][]llm.StreamEvent{
			{
				{Kind: "text_delta", Text: "let me look"},
				{Kind: "tool_start", ToolID: "tu1", ToolName: "Bash"},
				{Kind: "tool_delta", PartialJSON: string(input)},
				{Kind: "tool_stop"},
				{Kind: "stop", StopReason: "tool_use"},
			},
			{
				{Kind: "text_delta", Text: "done"},
				{Kind: "stop", StopReason: "end_turn"},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	addedLook := 0
	err = s.RunTurn(context.Background(), "look around", func(ev Event) error {
		if ev.Type != "item.started" || ev.Data == nil || ev.Data["itemKind"] != "assistant" {
			return nil
		}
		if strings.Contains(deltaText(ev.Data["message"]), "let me look") {
			addedLook++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if addedLook != 1 {
		t.Fatalf("assistant text message_added=%d, want 1; messages=%#v", addedLook, s.messages)
	}
	lookMsgs := 0
	for _, msg := range s.messages {
		if msg.Message.Role == "assistant" && strings.Contains(msg.text(), "let me look") {
			lookMsgs++
		}
	}
	if lookMsgs != 1 {
		t.Fatalf("transcript assistant texts with preamble=%d, want 1", lookMsgs)
	}
}

func TestRunTurnKeepsGoingUntilModelStops(t *testing.T) {
	dir := t.TempDir()
	input, _ := json.Marshal(map[string]any{"command": "pwd"})
	toolRound := []llm.StreamEvent{
		{Kind: "tool_start", ToolID: "tu", ToolName: "Bash"},
		{Kind: "tool_delta", PartialJSON: string(input)},
		{Kind: "tool_stop"},
		{Kind: "stop", StopReason: "tool_use"},
	}
	events := make([][]llm.StreamEvent, 0, 6)
	for i := 0; i < 5; i++ {
		round := append([]llm.StreamEvent(nil), toolRound...)
		round[0].ToolID = "tu" + string(rune('1'+i))
		events = append(events, round)
	}
	events = append(events, []llm.StreamEvent{
		{Kind: "text_delta", Text: "final analysis here"},
		{Kind: "stop", StopReason: "end_turn"},
	})
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-loop",
		CWD:       dir,
		Snapshot:  envSnapshot(map[string]string{"CWD": dir, "WS_GIT_WORKTREE": dir}),
		Streamer:  &fakeStreamer{events: events},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	var reason, status string
	err = s.RunTurn(context.Background(), "keep going", func(ev Event) error {
		if ev.Type == "turn.terminal" && ev.Data != nil {
			status, _ = ev.Data["status"].(string)
			reason, _ = ev.Data["reason"].(string)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if status != "resolved" || reason != "" {
		t.Fatalf("status=%q reason=%q, want resolved with no reason", status, reason)
	}
}

func TestRunTurnMaxTurnsCompactsThenContinues(t *testing.T) {
	dir := t.TempDir()
	input, _ := json.Marshal(map[string]any{"command": "true"})
	fs := &fakeStreamer{events: make([][]llm.StreamEvent, 0, kernel.MaxPromptTurns+1)}
	for i := 0; i < kernel.MaxPromptTurns; i++ {
		fs.events = append(fs.events, []llm.StreamEvent{
			{Kind: "tool_start", ToolID: "tu" + strconv.Itoa(i), ToolName: "Bash"},
			{Kind: "tool_delta", PartialJSON: string(input)},
			{Kind: "tool_stop"},
			{Kind: "stop", StopReason: "tool_use"},
		})
	}
	// compact 后继续一轮纯文本收口（compact 摘要由 fakeStreamer 旁路，不消耗 events）。
	fs.events = append(fs.events, []llm.StreamEvent{
		{Kind: "text_delta", Text: "continued after compact"},
		{Kind: "stop", StopReason: "end_turn"},
	})
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-max-turns-continue",
		CWD:       dir,
		Snapshot:  envSnapshot(map[string]string{"CWD": dir, "WS_GIT_WORKTREE": dir}),
		Streamer:  fs,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	var reason, status, result string
	err = s.RunTurn(context.Background(), "keep going", func(ev Event) error {
		if ev.Type == "turn.terminal" && ev.Data != nil {
			status, _ = ev.Data["status"].(string)
			reason, _ = ev.Data["reason"].(string)
			result, _ = ev.Data["resultText"].(string)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if status != "resolved" || reason != "" {
		t.Fatalf("status=%q reason=%q, want resolved", status, reason)
	}
	if !strings.Contains(result, "continued after compact") {
		t.Fatalf("result=%q", result)
	}
}

func TestRunTurnEmptyOutputFailed(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-empty",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer: &fakeStreamer{events: [][]llm.StreamEvent{{
			{Kind: "stop", StopReason: "end_turn"},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var reason, status string
	err = s.RunTurn(context.Background(), "hi", func(ev Event) error {
		if ev.Type == "turn.terminal" && ev.Data != nil {
			status, _ = ev.Data["status"].(string)
			reason, _ = ev.Data["reason"].(string)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if status != "failed" || reason != "empty_output" {
		t.Fatalf("status=%q reason=%q, want failed empty_output", status, reason)
	}
}

func TestRunTurnToolsThenEmptyResolves(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hi"), 0o644)
	input, _ := json.Marshal(map[string]any{"file_path": filepath.Join(dir, "a.txt")})
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-tools-empty",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer: &fakeStreamer{events: [][]llm.StreamEvent{
			{
				{Kind: "tool_start", ToolID: "tu1", ToolName: "Read"},
				{Kind: "tool_delta", PartialJSON: string(input)},
				{Kind: "tool_stop"},
				{Kind: "stop", StopReason: "tool_use"},
			},
			{
				{Kind: "stop", StopReason: "end_turn"},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var reason, status string
	err = s.RunTurn(context.Background(), "read it", func(ev Event) error {
		if ev.Type == "turn.terminal" && ev.Data != nil {
			status, _ = ev.Data["status"].(string)
			reason, _ = ev.Data["reason"].(string)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if status != "resolved" || reason != "" {
		t.Fatalf("status=%q reason=%q, want resolved", status, reason)
	}
}

func TestApplyRuntimeSnapshotReplacesEnvAndConfig(t *testing.T) {
	dir := t.TempDir()
	first := envSnapshot(map[string]string{"OLD_KEY": "stale", "WS_PERMISSION_MODE": "default", "CWD": "/old-cwd"})
	s, err := Open(context.Background(), OpenOptions{SessionID: "s-hot", CWD: dir, Snapshot: first})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	next := envSnapshot(map[string]string{"WS_PERMISSION_MODE": "default", "CWD": dir, "WS_GIT_WORKTREE": dir})
	next.Spec.Model = kernel.RuntimeModel{Protocol: "anthropic", BaseURL: "https://a.test", Name: "m-2", APIKey: "k-2"}
	if err := s.ApplyRuntimeSnapshot(context.Background(), next); err != nil {
		t.Fatal(err)
	}
	cfg := s.config()
	if _, ok := cfg.env["OLD_KEY"]; ok {
		t.Fatal("stale env key should be gone")
	}
	if !strings.Contains(cfg.systemPrompt, "CWD="+dir) || strings.Contains(cfg.systemPrompt, "/old-cwd") {
		t.Fatalf("prompt=%q", cfg.systemPrompt)
	}
	if st, ok := cfg.streamer.(llm.AnthropicStreamer); !ok || st.Config.Model != "m-2" || st.Config.APIKey != "k-2" || cfg.model != "m-2" {
		t.Fatalf("streamer=%#v model=%q", cfg.streamer, cfg.model)
	}
}

func TestRunTurnAbortEmitsCancelled(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	s, err := Open(ctx, OpenOptions{
		SessionID: "s-abort",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer:  &cancelOnStream{cancel: cancel},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var status string
	err = s.RunTurn(ctx, "hi", func(ev Event) error {
		if ev.Type == "turn.terminal" && ev.Data != nil {
			status, _ = ev.Data["status"].(string)
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
	if status != "cancelled" {
		t.Fatalf("status=%q, want cancelled", status)
	}
}

type cancelOnStream struct {
	cancel context.CancelFunc
}

func (c *cancelOnStream) Stream(ctx context.Context, req llm.StreamRequest) (<-chan llm.StreamEvent, error) {
	_ = req
	c.cancel()
	ch := make(chan llm.StreamEvent)
	go func() {
		defer close(ch)
		<-ctx.Done()
	}()
	return ch, nil
}

func deltaText(raw any) string {
	row, _ := raw.(map[string]any)
	if row == nil {
		return ""
	}
	payload, _ := row["message"].(map[string]any)
	if payload == nil {
		return ""
	}
	content, _ := payload["content"].([]any)
	var b strings.Builder
	for _, item := range content {
		block, _ := item.(map[string]any)
		if block == nil {
			continue
		}
		if t, _ := block["text"].(string); t != "" {
			b.WriteString(t)
		}
	}
	return b.String()
}

func TestRunTurnPromptTooLong(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-ptl",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer: &fakeStreamer{events: [][]llm.StreamEvent{
			{{Kind: "error", Err: llm.ErrPromptTooLong}},
			{{Kind: "error", Err: llm.ErrPromptTooLong}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var reason string
	err = s.RunTurn(context.Background(), "hi", func(ev Event) error {
		if ev.Type == "turn.terminal" && ev.Data != nil {
			reason, _ = ev.Data["reason"].(string)
		}
		return nil
	})
	if !errors.Is(err, llm.ErrPromptTooLong) {
		t.Fatalf("err=%v", err)
	}
	if reason != "prompt_too_long" {
		t.Fatalf("reason=%q", reason)
	}
}

func TestRunTurnPromptTooLongRecovers(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-ptl-ok",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer: &fakeStreamer{events: [][]llm.StreamEvent{
			{{Kind: "error", Err: llm.ErrPromptTooLong}},
			{{Kind: "text_delta", Text: "after compact"}, {Kind: "stop", StopReason: "end_turn"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var status string
	err = s.RunTurn(context.Background(), "hi", func(ev Event) error {
		if ev.Type == "turn.terminal" && ev.Data != nil {
			status, _ = ev.Data["status"].(string)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if status != "resolved" {
		t.Fatalf("status=%q", status)
	}
}

func TestRunTurnMaxTokensResumes(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-mt",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer: &fakeStreamer{events: [][]llm.StreamEvent{
			{{Kind: "text_delta", Text: "partial"}, {Kind: "stop", StopReason: "max_tokens"}},
			{{Kind: "text_delta", Text: " continued"}, {Kind: "stop", StopReason: "end_turn"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var status string
	err = s.RunTurn(context.Background(), "hi", func(ev Event) error {
		if ev.Type == "turn.terminal" && ev.Data != nil {
			status, _ = ev.Data["status"].(string)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if status != "resolved" {
		t.Fatalf("status=%q", status)
	}
	if s.outputTokenCap != tools.EscalatedMaxTokens {
		t.Fatalf("cap=%d", s.outputTokenCap)
	}
	foundResume := false
	for _, msg := range s.messages {
		if strings.Contains(msg.SummaryText(), "Output token limit hit") {
			foundResume = true
		}
	}
	if !foundResume {
		t.Fatal("expected resume user message")
	}
}

func TestRunTurnClear(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-clear",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer:  &fakeStreamer{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.messages = []Message{newUserTextMessage("old")}
	var status, result string
	err = s.RunTurn(context.Background(), "/clear", func(ev Event) error {
		if ev.Type == "turn.terminal" && ev.Data != nil {
			status, _ = ev.Data["status"].(string)
			result, _ = ev.Data["resultText"].(string)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if status != "resolved" || !strings.Contains(result, "cleared") {
		t.Fatalf("status=%q result=%q", status, result)
	}
	if len(s.messages) != 0 {
		t.Fatalf("messages=%d", len(s.messages))
	}
}

func isolateSkillEnv(t *testing.T) {
	t.Helper()
	t.Setenv("AGENT_PACKAGE_ROOT", t.TempDir())
	t.Setenv("WS_PROJECT_ROOT", t.TempDir())
	t.Setenv("WS_AGENTS_ROOT", t.TempDir())
	t.Setenv("AUTOAI_HOME", t.TempDir())
}

// writeLoopPlugin 在工作空间 ws 写一个同名技能的插件，技能正文为 body。
func writeLoopPlugin(t *testing.T, ws, name, body string) {
	t.Helper()
	root := writePluginPackage(t, ws, name, "1.0.0", name)
	plugintest.Write(t, root, map[string]string{"skills/" + name + "/SKILL.md": body})
}

func TestRunTurnResumeEmptySealsDanglingAndSkipsLLMUser(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-resume-empty",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer: &fakeStreamer{events: [][]llm.StreamEvent{{
			{Kind: "text_delta", Text: "continued"},
			{Kind: "stop", StopReason: "end_turn"},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.messages = []Message{
		newUserTextMessage("earlier"),
		newAssistantMessage([]Block{
			{Type: "text", Text: "running"},
			{Type: "tool_use", ID: "old1", Name: "Bash", Input: map[string]any{"command": "sleep 100"}},
		}),
	}
	if err := s.RunTurnOpts(context.Background(), "", TurnOptions{Beat: "resume"}, func(Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	emptyUser := false
	sealed := false
	for _, m := range s.messages {
		if m.Message.Role == "user" && userMessageEmptyForLLM(m) {
			emptyUser = true
		}
		for _, b := range m.Message.Content {
			if b.Type == "tool_result" && b.ToolUseID == "old1" {
				sealed = true
			}
		}
	}
	if !emptyUser {
		t.Fatal("resume must keep empty user message for UI marker")
	}
	if !sealed {
		t.Fatal("dangling tool_use must be sealed before continue")
	}
	for _, m := range messagesToLLM(s.messages) {
		if m.Role != "user" {
			continue
		}
		emptyTextOnly := true
		for _, b := range m.Content {
			if b.Type == "tool_result" || strings.TrimSpace(b.Text) != "" || len(b.Images) > 0 {
				emptyTextOnly = false
				break
			}
		}
		if emptyTextOnly {
			t.Fatalf("empty resume user must not reach LLM: %+v", m)
		}
	}
}

func TestRunTurnDebugSlashLoadsSkill(t *testing.T) {
	isolateSkillEnv(t)
	dir := t.TempDir()
	writeLoopPlugin(t, dir, "debug", "# Debug\nuse debugger")
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-debug",
		CWD:       dir,
		Desktop:   localDesk(dir),
		Snapshot:  bundleSnapshot(t, dir, "debug"),
		Streamer: &fakeStreamer{events: [][]llm.StreamEvent{{
			{Kind: "text_delta", Text: "ok"},
			{Kind: "stop", StopReason: "end_turn"},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.RunTurn(context.Background(), "/debug https://example.test/m/1", func(Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if len(s.messages) < 2 {
		t.Fatalf("messages=%d", len(s.messages))
	}
	meta := s.messages[0].Message.Content[0].Text
	body := s.messages[1].Message.Content[0].Text
	if !strings.Contains(meta, "<command-name>/debug</command-name>") || !strings.Contains(meta, "https://example.test/m/1") {
		t.Fatalf("metadata=%q", meta)
	}
	if strings.HasPrefix(meta, "/debug ") {
		t.Fatalf("raw slash leaked: %q", meta)
	}
	if !s.messages[1].IsMeta {
		t.Fatal("skill body must be isMeta (hidden in UI)")
	}
	if !strings.Contains(body, "Base directory for this skill:") || !strings.Contains(body, "use debugger") {
		t.Fatalf("skill body=%q", body)
	}
}

func TestRunTurnDebugCommandXMLLoadsSkill(t *testing.T) {
	isolateSkillEnv(t)
	dir := t.TempDir()
	writeLoopPlugin(t, dir, "debug", "# Debug\nxml path")
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-debug-xml",
		CWD:       dir,
		Desktop:   localDesk(dir),
		Snapshot:  bundleSnapshot(t, dir, "debug"),
		Streamer: &fakeStreamer{events: [][]llm.StreamEvent{{
			{Kind: "text_delta", Text: "ok"},
			{Kind: "stop", StopReason: "end_turn"},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	xml := "<command-message>debug</command-message>\n<command-name>/debug</command-name>\n<command-args>https://example.test/m/2</command-args>"
	if err := s.RunTurn(context.Background(), xml, func(Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	joined := ""
	for _, m := range s.messages {
		if len(m.Message.Content) > 0 {
			joined += m.Message.Content[0].Text + "\n"
		}
	}
	if !strings.Contains(joined, "<command-name>/debug</command-name>") || !strings.Contains(joined, "xml path") {
		t.Fatalf("joined=%s", joined)
	}
}

func TestRunTurnMissingSkillFails(t *testing.T) {
	isolateSkillEnv(t)
	dir := t.TempDir()
	writeLoopPlugin(t, dir, "debug", "# Debug")
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-debug-miss",
		CWD:       dir,
		Desktop:   localDesk(dir),
		Snapshot:  bundleSnapshot(t, dir, "debug"),
		Streamer:  &fakeStreamer{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	skillPath := filepath.Join(dir, plugins.WorkspaceDir, "debug", "skills", "debug", "SKILL.md")
	if err := os.Remove(skillPath); err != nil {
		t.Fatal(err)
	}
	var status, reason, result string
	err = s.RunTurn(context.Background(), "/debug https://x", func(ev Event) error {
		if ev.Type == "turn.terminal" && ev.Data != nil {
			status, _ = ev.Data["status"].(string)
			reason, _ = ev.Data["reason"].(string)
			result, _ = ev.Data["resultText"].(string)
		}
		return nil
	})
	if err == nil {
		t.Fatal("expected load error")
	}
	if status != "failed" || reason != "skill_load" || !strings.Contains(result, "debug") {
		t.Fatalf("status=%q reason=%q result=%q", status, reason, result)
	}
}

func TestRunTurnUnknownSlashStaysPlainText(t *testing.T) {
	isolateSkillEnv(t)
	dir := t.TempDir()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-shrug",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer: &fakeStreamer{events: [][]llm.StreamEvent{{
			{Kind: "text_delta", Text: "ok"},
			{Kind: "stop", StopReason: "end_turn"},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.RunTurn(context.Background(), "/shrug hello", func(Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if len(s.messages) == 0 || s.messages[0].Message.Content[0].Text != "/shrug hello" {
		t.Fatalf("messages=%#v", s.messages)
	}
}

func TestRunTurnXMLClear(t *testing.T) {
	isolateSkillEnv(t)
	dir := t.TempDir()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-xml-clear",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer:  &fakeStreamer{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.messages = []Message{newUserTextMessage("old")}
	var status, result string
	err = s.RunTurn(context.Background(), "<command-name>/clear</command-name>", func(ev Event) error {
		if ev.Type == "turn.terminal" && ev.Data != nil {
			status, _ = ev.Data["status"].(string)
			result, _ = ev.Data["resultText"].(string)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if status != "resolved" || !strings.Contains(result, "cleared") {
		t.Fatalf("status=%q result=%q", status, result)
	}
	if len(s.messages) != 0 {
		t.Fatalf("messages=%d", len(s.messages))
	}
}

func TestApplyRuntimeSnapshotStripsMCPTools(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-reload",
		CWD:       dir,
		Snapshot:  envSnapshot(map[string]string{"WS_PERMISSION_MODE": "default"}),
		Streamer:  &fakeStreamer{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_ = s.updateConfig(func(c *runtimeConfig) error {
		c.tools = append(c.tools, tools.NewMCPTool(mcp.Tool{Server: "inbox", Name: "search", ReadOnly: true}, false))
		return nil
	})
	if tools.Find(s.config().tools, "mcp__inbox__search") == nil {
		t.Fatal("setup")
	}
	if err := s.ApplyRuntimeSnapshot(context.Background(), envSnapshot(map[string]string{
		"WS_PERMISSION_MODE": "default",
		"CWD":                dir,
		"WS_GIT_WORKTREE":    dir,
	})); err != nil {
		t.Fatal(err)
	}
	cfg := s.config()
	if tools.Find(cfg.tools, "mcp__inbox__search") != nil {
		t.Fatal("reload should drop stale MCP tools before reconnect")
	}
	if cfg.cwd != dir {
		t.Fatalf("cwd=%q", cfg.cwd)
	}
}
