package agentloop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/desktop/desktoptest"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/runner"
)

func TestToolResultBudget(t *testing.T) {
	big := strings.Repeat("x", defaultBudgetChars+100)
	msgs := []Message{{
		Type: "user",
		Message: Payload{Role: "user", Content: []Block{{
			Type: "tool_result", Content: big, ToolUseID: "1",
		}}},
	}}
	out := applyToolResultBudget(msgs, defaultBudgetChars)
	text, _ := out[0].Message.Content[0].Content.(string)
	if len(text) >= len(big) {
		t.Fatalf("expected truncation")
	}
}

func TestToolResultBudgetBotUsesTighterCap(t *testing.T) {
	botCap := kernel.ToolResultBudgetChars(kernel.CompactBot)
	big := strings.Repeat("x", botCap+100)
	msgs := []Message{{
		Type: "user",
		Message: Payload{Role: "user", Content: []Block{{
			Type: "tool_result", Content: big, ToolUseID: "1",
		}}},
	}}
	s := &Session{messages: msgs, compactPolicy: kernel.CompactBot}
	out := s.budgetedMessages()
	text, _ := out[0].Message.Content[0].Content.(string)
	if utf8.RuneCountInString(strings.TrimSuffix(text, truncatedToolResultSuffix)) != botCap {
		t.Fatalf("bot budget want %d runes before suffix, got %q len=%d", botCap, text[:80], utf8.RuneCountInString(text))
	}
	normal := applyToolResultBudget(msgs, kernel.ToolResultBudgetChars(kernel.CompactNormal))
	nText, _ := normal[0].Message.Content[0].Content.(string)
	if utf8.RuneCountInString(nText) <= utf8.RuneCountInString(text) {
		t.Fatalf("normal budget should keep more than bot")
	}
}

func bashRound(id, body string) []Message {
	return []Message{
		{Type: "assistant", Message: Payload{Role: "assistant", Content: []Block{
			{Type: "tool_use", ID: id, Name: "Bash"},
		}}},
		{Type: "user", Message: Payload{Role: "user", Content: []Block{
			{Type: "tool_result", ToolUseID: id, Content: body},
		}}},
	}
}

func TestMicrocompactBelowThresholdKeepsBash(t *testing.T) {
	bashBody := strings.Repeat("B", 500)
	var msgs []Message
	for i := 0; i < 11; i++ {
		msgs = append(msgs, bashRound(fmt.Sprintf("b%d", i), bashBody)...)
	}
	out, _ := microcompact(msgs)
	text, _ := out[1].Message.Content[0].Content.(string)
	if text != bashBody {
		t.Fatalf("below 12 compactable tools should keep Bash, got %q", text)
	}
}

func TestCompactCycleKeepsHistoryWithoutContextPressure(t *testing.T) {
	bashBody := strings.Repeat("B", 500)
	var msgs []Message
	for i := 0; i < 20; i++ {
		msgs = append(msgs, bashRound(fmt.Sprintf("b%d", i), bashBody)...)
	}
	s := &Session{messages: msgs, readFiles: tools.NewReadFileCache(), lastAPIInputTokens: 1000}
	if err := s.applyCompactCycle(context.Background(), compactOpts{isAuto: true}); err != nil {
		t.Fatal(err)
	}
	first, _ := s.messages[1].Message.Content[0].Content.(string)
	if first != bashBody {
		t.Fatalf("count-based clear must stay off without context pressure, got %q", first)
	}
}

func TestSoftTrimBeforeModelClearsOnBotSoftBand(t *testing.T) {
	bashBody := strings.Repeat("B", 800)
	var msgs []Message
	for i := 0; i < 10; i++ {
		msgs = append(msgs, bashRound(fmt.Sprintf("b%d", i), bashBody)...)
	}
	s := &Session{
		messages:           msgs,
		readFiles:          tools.NewReadFileCache(),
		compactPolicy:      kernel.CompactBot,
		lastAPIInputTokens: 95_000, // above 0.65×(~125k) soft floor, below auto threshold
	}
	s.softTrimBeforeModel()
	first, _ := s.messages[1].Message.Content[0].Content.(string)
	if first != clearedToolResultMsg {
		t.Fatalf("bot soft trim should clear old Bash bodies, got %q", first)
	}
}

func TestSoftTrimBeforeModelSkipsNormal(t *testing.T) {
	bashBody := strings.Repeat("B", 800)
	var msgs []Message
	for i := 0; i < 10; i++ {
		msgs = append(msgs, bashRound(fmt.Sprintf("b%d", i), bashBody)...)
	}
	s := &Session{
		messages:           msgs,
		readFiles:          tools.NewReadFileCache(),
		compactPolicy:      kernel.CompactNormal,
		lastAPIInputTokens: 95_000,
	}
	s.softTrimBeforeModel()
	first, _ := s.messages[1].Message.Content[0].Content.(string)
	if first != bashBody {
		t.Fatalf("normal session must not soft-trim, got %q", first)
	}
}

func TestTokenCountUsesMaxOfAPIAndEstimate(t *testing.T) {
	msgs := []Message{{Type: "user", Message: Payload{Role: "user", Content: []Block{{Type: "text", Text: strings.Repeat("字", 400)}}}}}
	s := &Session{lastAPIInputTokens: 50}
	got := s.tokenCountWithEstimation(msgs)
	est := estimateMessageTokens(msgs)
	if est <= 50 {
		t.Fatalf("fixture estimate=%d should exceed lastAPI", est)
	}
	if got != est {
		t.Fatalf("want estimate %d when larger than lastAPI, got %d", est, got)
	}
	s.lastAPIInputTokens = est + 100
	if got := s.tokenCountWithEstimation(msgs); got != est+100 {
		t.Fatalf("want lastAPI when larger, got %d", got)
	}
}

func TestForgetClearedReadsRestoresReadability(t *testing.T) {
	files := tools.NewReadFileCache()
	files.RememberRead("/tmp/a.go", 123, 1, 2000, "package a\n", false)
	files.RememberToolUsePath("r1", "/tmp/a.go")
	files.RememberRead("/tmp/b.go", 456, 1, 2000, "package b\n", false)
	files.RememberToolUsePath("r2", "/tmp/b.go")
	if _, ok := files.Get("/tmp/a.go"); !ok {
		t.Fatal("expected cached read")
	}
	s := &Session{readFiles: files}
	msgs := []Message{
		{Type: "assistant", Message: Payload{Role: "assistant", Content: []Block{
			{Type: "tool_use", ID: "r1", Name: "Read", Input: map[string]any{"file_path": "/tmp/a.go"}},
			{Type: "tool_use", ID: "r2", Name: "Read", Input: map[string]any{"file_path": "/tmp/b.go"}},
		}}},
		{Type: "user", Message: Payload{Role: "user", Content: []Block{
			{Type: "tool_result", ToolUseID: "r1", Content: clearedToolResultMsg},
			{Type: "tool_result", ToolUseID: "r2", Content: "package b" + truncatedToolResultSuffix},
		}}},
	}
	s.forgetClearedReads(msgs)
	if _, ok := files.Get("/tmp/a.go"); ok {
		t.Fatal("cleared Read must drop the dedup entry so the path reads again")
	}
	if _, ok := files.Get("/tmp/b.go"); ok {
		t.Fatal("truncated Read must drop the dedup entry so the path reads again")
	}
}

func TestMicrocompactClearsOldIncludingRead(t *testing.T) {
	readBody := strings.Repeat("R", 500)
	bashBody := strings.Repeat("B", 500)
	msgs := []Message{
		{Type: "assistant", Message: Payload{Role: "assistant", Content: []Block{
			{Type: "tool_use", ID: "r1", Name: "Read", Input: map[string]any{"file_path": "license.go"}},
		}}},
		{Type: "user", Message: Payload{Role: "user", Content: []Block{
			{Type: "tool_result", ToolUseID: "r1", Content: readBody},
		}}},
	}
	for i := 0; i < 12; i++ {
		msgs = append(msgs, bashRound(fmt.Sprintf("b%d", i), bashBody)...)
	}
	out, _ := microcompact(msgs)
	readText, _ := out[1].Message.Content[0].Content.(string)
	if readText != clearedToolResultMsg {
		t.Fatalf("old Read result should clear (align COMPACTABLE_TOOLS), got %q", readText)
	}
	firstBash, _ := out[3].Message.Content[0].Content.(string)
	if firstBash != clearedToolResultMsg {
		t.Fatalf("old Bash result should clear, got %q", firstBash)
	}
	lastBash, _ := out[len(out)-1].Message.Content[0].Content.(string)
	if lastBash != bashBody {
		t.Fatalf("recent Bash should stay, got %q", lastBash)
	}
}

func TestRestorePostCompactInjectsReadFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.go")
	if err := os.WriteFile(path, []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := tools.NewReadFileCache()
	st, _ := os.Stat(path)
	files.RememberRead(path, st.ModTime().UnixNano(), 1, 2000, "package a\n", false)
	out := restorePostCompact(context.Background(), desktoptest.NewLocalDesktop("test", dir), files.Snapshot(), nil)
	if len(out) != 1 || !strings.Contains(out[0].text(), "package a") {
		t.Fatalf("expected restored file, got %#v", out)
	}
}

func TestFormatCompactSummaryStripsAnalysis(t *testing.T) {
	raw := "<analysis>scratch</analysis>\n<summary>keep me</summary>"
	got := formatCompactSummary(raw)
	if strings.Contains(got, "scratch") || !strings.Contains(got, "keep me") {
		t.Fatalf("got %q", got)
	}
}

func TestTruncateHeadForPTLRetry(t *testing.T) {
	var msgs []Message
	for i := 0; i < 10; i++ {
		msgs = append(msgs,
			Message{Type: "assistant", RoundID: fmt.Sprintf("r%d", i), Message: Payload{Role: "assistant", Content: []Block{{Type: "text", Text: "a"}}}},
			Message{Type: "user", Message: Payload{Role: "user", Content: []Block{{Type: "text", Text: "u"}}}},
		)
	}
	out := truncateHeadForPTLRetry(msgs)
	if out == nil || len(out) >= len(msgs) {
		t.Fatalf("expected truncated, got %d", len(out))
	}
}

func TestIsPromptTooLongContextWindow(t *testing.T) {
	err := fmt.Errorf("llm http 502: {\"error\":{\"message\":\"Your input exceeds the context window of this model\"}}")
	if !isPromptTooLong(err) {
		t.Fatal("context window exceeds must count as prompt_too_long")
	}
	if !isPromptTooLong(fmt.Errorf("%w: wrapped", llm.ErrPromptTooLong)) {
		t.Fatal("errors.Is ErrPromptTooLong must match")
	}
}

func TestShrinkMessagesForCompact(t *testing.T) {
	var msgs []Message
	for i := 0; i < 40; i++ {
		body := strings.Repeat("x", 4000)
		msgs = append(msgs,
			Message{Type: "user", RoundID: fmt.Sprintf("r%d", i), Message: Payload{Role: "user", Content: []Block{{Type: "text", Text: body}}}},
			Message{Type: "assistant", RoundID: fmt.Sprintf("r%d", i), Message: Payload{Role: "assistant", Content: []Block{{Type: "text", Text: body}}}},
		)
	}
	before := estimateMessageTokens(msgs)
	out := shrinkMessagesForCompact(msgs, 20_000)
	after := estimateMessageTokens(out)
	if after > 20_000 {
		t.Fatalf("expected under budget, before=%d after=%d len=%d", before, after, len(out))
	}
	if len(out) >= len(msgs) {
		t.Fatalf("expected fewer messages, before=%d after=%d", len(msgs), len(out))
	}
}

func TestShrinkMessagesForCompactUserOnlyStream(t *testing.T) {
	// ACP 灌库：大量无 assistant RoundID 的 user/tool_result，按 round 分组砍不动。
	var msgs []Message
	for i := 0; i < 80; i++ {
		body := strings.Repeat("y", 5000)
		msgs = append(msgs, Message{
			Type: "user",
			UUID: fmt.Sprintf("u%d", i),
			Message: Payload{Role: "user", Content: []Block{{
				Type: "tool_result", ToolUseID: fmt.Sprintf("t%d", i), Content: body,
			}}},
		})
	}
	out := shrinkMessagesForCompact(msgs, 15_000)
	if estimateMessageTokens(out) > 15_000 {
		t.Fatalf("user-only stream still over budget: tokens=%d len=%d", estimateMessageTokens(out), len(out))
	}
	if len(out) >= len(msgs) {
		t.Fatalf("expected fewer messages, got %d", len(out))
	}
}

func TestForceCompactHardClampsOverCeiling(t *testing.T) {
	var msgs []Message
	for i := 0; i < 200; i++ {
		msgs = append(msgs, newUserTextMessage(strings.Repeat("word ", 800)))
	}
	s := &Session{messages: msgs, readFiles: tools.NewReadFileCache()}
	s.cfg.Store(&runtimeConfig{env: map[string]string{"AGENTLOOP_CONTEXT_WINDOW": "100000"}})
	s.SetCompactPolicy(kernel.CompactBot)
	before := estimateMessageTokens(s.messages)
	if before < s.autoCompactThreshold() {
		t.Fatalf("fixture too small: tokens=%d threshold=%d", before, s.autoCompactThreshold())
	}
	if err := s.ForceCompactHard(context.Background()); err != nil {
		t.Logf("ForceCompactHard err (ok if clamped): %v", err)
	}
	after := estimateMessageTokens(s.messages)
	if after > s.autoCompactThreshold() {
		t.Fatalf("still over ceiling: tokens=%d threshold=%d msgs=%d", after, s.autoCompactThreshold(), len(s.messages))
	}
}

func TestShouldAutoCompactThreshold(t *testing.T) {
	s := &Session{lastAPIInputTokens: 90_000}
	s.cfg.Store(&runtimeConfig{env: map[string]string{"AGENTLOOP_CONTEXT_WINDOW": "100000"}})
	if !s.shouldAutoCompact() {
		t.Fatal("expected autocompact above threshold")
	}
	s.lastAPIInputTokens = 1000
	if s.shouldAutoCompact() {
		t.Fatal("expected no autocompact below threshold")
	}
	_ = s.updateConfig(func(c *runtimeConfig) error { c.env["DISABLE_AUTO_COMPACT"] = "1"; return nil })
	s.lastAPIInputTokens = 90_000
	if s.shouldAutoCompact() {
		t.Fatal("DISABLE_AUTO_COMPACT should suppress")
	}
}

func TestAutoCompactCeilingByPolicy(t *testing.T) {
	s := &Session{}
	s.cfg.Store(&runtimeConfig{env: map[string]string{"AGENTLOOP_CONTEXT_WINDOW": "400000"}})
	s.SetCompactPolicy(kernel.CompactBot)
	if got := s.autoCompactCeiling(); got != kernel.BotCompactTokens {
		t.Fatalf("bot ceiling=%d want %d", got, kernel.BotCompactTokens)
	}
	s.SetCompactPolicy(kernel.CompactNormal)
	// 400k 模型窗 − 20k 输出预留 = 380k。
	if got := s.autoCompactCeiling(); got != 380_000 {
		t.Fatalf("normal ceiling=%d want 380000", got)
	}
	s.cfg.Store(&runtimeConfig{env: map[string]string{"AGENTLOOP_CONTEXT_WINDOW": "100000"}})
	s.SetCompactPolicy(kernel.CompactBot)
	// 100k − 20k = 80k，低于本尊门闩。
	if got := s.autoCompactCeiling(); got != 80_000 {
		t.Fatalf("bot under model=%d want 80000", got)
	}
}

func TestOpenCompactsOversizedSnapshot(t *testing.T) {
	dir := t.TempDir()
	var snap []map[string]any
	for i := 0; i < 60; i++ {
		body := strings.Repeat("z", 6000)
		snap = append(snap,
			newUserTextMessage(body).envelopeMap(),
			newAssistantMessage([]Block{{Type: "text", Text: body}}).envelopeMap(),
		)
	}
	before := estimateMessageTokens(messagesFromSnapshot(snap))
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-open-compact",
		CWD:       dir,
		// 固定小窗，验收冷启动压缩与默认 1M 窗解耦。
		Snapshot: runner.RuntimeConfigSnapshot{
			Messages: snap,
			Spec:     kernel.RuntimeSpec{Env: map[string]string{"AGENTLOOP_CONTEXT_WINDOW": "40000"}},
		},
		Streamer: &fakeStreamer{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	after := estimateMessageTokens(s.messages)
	if after >= before {
		t.Fatalf("open must shrink oversized snapshot: before=%d after=%d msgs=%d", before, after, len(s.messages))
	}
	if after >= s.autoCompactThreshold() && len(s.messages) > 10 {
		t.Fatalf("still over budget after open compact: tokens=%d threshold=%d msgs=%d", after, s.autoCompactThreshold(), len(s.messages))
	}
}

func TestRememberSkillDedupesByName(t *testing.T) {
	s := &Session{}
	s.rememberSkill("desktop", "/a/desktop", "body-v1")
	s.rememberSkill("decide", "/a/decide", "decide-body")
	s.rememberSkill("Desktop", "/a/desktop", "body-v3")
	if len(s.invokedSkills) != 2 {
		t.Fatalf("expected 2 unique skills, got %d %#v", len(s.invokedSkills), s.invokedSkills)
	}
	if s.invokedSkills[0].Name != "decide" || s.invokedSkills[0].Content != "decide-body" {
		t.Fatalf("older unique skill should stay first: %#v", s.invokedSkills[0])
	}
	last := s.invokedSkills[1]
	if last.Name != "Desktop" || last.Content != "body-v3" || last.Path != "/a/desktop" {
		t.Fatalf("same name should upsert and move to end: %#v", last)
	}
}

func TestRestoreInvokedSkillsDedupesDuplicates(t *testing.T) {
	desktopBody := strings.Repeat("D", 4000)
	decideBody := strings.Repeat("E", 3000)
	s := &Session{}
	for i := 0; i < 12; i++ {
		s.invokedSkills = append(s.invokedSkills, invokedSkill{
			Name: "desktop", Path: "/p/desktop", Content: desktopBody + fmt.Sprintf("-%d", i),
		})
	}
	for i := 0; i < 4; i++ {
		s.invokedSkills = append(s.invokedSkills, invokedSkill{
			Name: "decide", Path: "/p/decide", Content: decideBody + fmt.Sprintf("-%d", i),
		})
	}
	msgs, kept := s.restoreInvokedSkills()
	if len(msgs) != 1 {
		t.Fatalf("expected one restore message, got %d", len(msgs))
	}
	text := msgs[0].text()
	if n := strings.Count(text, "# skill desktop "); n != 1 {
		t.Fatalf("desktop should appear once, got %d\n%s", n, text[:min(400, len(text))])
	}
	if n := strings.Count(text, "# skill decide "); n != 1 {
		t.Fatalf("decide should appear once, got %d", n)
	}
	if !strings.Contains(text, "D-11") || !strings.Contains(text, "E-3") {
		t.Fatalf("should keep newest body per skill, got %q", text[len(text)-200:])
	}
	if len(kept) != 2 {
		t.Fatalf("kept ledger should be deduped, got %#v", kept)
	}
	if len(text) > 2*(4000+3000)+500 {
		t.Fatalf("restore text too large after dedupe: %d", len(text))
	}
}

func TestCompactRestoresEachSkillOnce(t *testing.T) {
	s := &Session{
		readFiles: tools.NewReadFileCache(),
		messages: []Message{
			{Type: "user", Message: Payload{Role: "user", Content: []Block{{Type: "text", Text: "hello"}}}},
			{Type: "assistant", Message: Payload{Role: "assistant", Content: []Block{{Type: "text", Text: "hi"}}}},
			{Type: "user", Message: Payload{Role: "user", Content: []Block{{Type: "text", Text: "again"}}}},
			{Type: "assistant", Message: Payload{Role: "assistant", Content: []Block{{Type: "text", Text: "ok"}}}},
		},
		sink: func(Event) error { return nil },
	}
	s.cfg.Store(&runtimeConfig{streamer: &scriptStreamer{}})
	body := "Base directory for this skill: /x\n\n# desktop skill body"
	for i := 0; i < 8; i++ {
		s.rememberSkill("desktop", "/x/desktop", body)
	}
	s.rememberSkill("decide", "/x/decide", "decide skill body")
	if err := s.ForceCompact(context.Background()); err != nil {
		t.Fatal(err)
	}
	var skillText string
	for _, m := range s.messages {
		if t := m.text(); strings.Contains(t, "Restored invoked skills after compact") {
			skillText = t
			break
		}
	}
	if skillText == "" {
		t.Fatalf("expected skill restore message in %#v", s.messages)
	}
	if n := strings.Count(skillText, "# skill desktop "); n != 1 {
		t.Fatalf("desktop once, got %d in %q", n, skillText)
	}
	if n := strings.Count(skillText, "# skill decide "); n != 1 {
		t.Fatalf("decide once, got %d", n)
	}
	if len(s.invokedSkills) != 2 {
		t.Fatalf("ledger should converge to 2, got %#v", s.invokedSkills)
	}
}

func TestForceCompactEmptyIsQuiet(t *testing.T) {
	if err := (*Session)(nil).ForceCompact(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := (&Session{}).ForceCompact(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestBotCompactPersistsDutyLedger(t *testing.T) {
	ws := t.TempDir()
	mem := filepath.Join(ws, ".autoai", "bots", "b-compact", "MEMORY.md")
	if err := os.MkdirAll(filepath.Dir(mem), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mem, []byte("# Index\n- 入口\n\n## 用户偏好\n- 短回复\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	summary := `<analysis>ok</analysis>
<summary>
1. Standing vs Current:
   - Standing: 每日早报
   - Current window: 扫IM
2. 岗位台账:
   - 日期：2026-11-10
   - 今日已完成：早报已发 08:40
   - 等待中：#250
   - 进行中 worker：（无）
   - 下次焦点：30 分钟后扫IM
3. User messages this window:
   - 继续岗位职责
5. Next step:
   - 扫IM后 sleep
</summary>`
	streamer := &scriptStreamer{compactSteps: []scriptStep{{
		events: []llm.StreamEvent{
			{Kind: "text_delta", Text: summary},
			{Kind: "stop", StopReason: "end_turn"},
		},
	}}}
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-bot-compact",
		CWD:       ws,
		Desktop:   localDesk(ws),
		Snapshot:  envSnapshot(map[string]string{kernel.KeyMemory: mem}),
		Streamer:  streamer,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.SetCompactPolicy(kernel.CompactBot)
	s.messages = []Message{
		newUserTextMessage("继续岗位职责\n本轮焦点：早报"),
		newAssistantMessage([]Block{{Type: "text", Text: "早报已发"}}),
	}
	if err := s.ForceCompact(context.Background()); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(mem)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "## "+kernel.DutyLedgerTitle) || !strings.Contains(string(raw), "早报已发 08:40") {
		t.Fatalf("duty ledger missing:\n%s", raw)
	}
	if !strings.Contains(s.config().systemPrompt, "早报已发 08:40") {
		t.Fatalf("system prompt missing ledger:\n%s", s.config().systemPrompt)
	}
	var cont string
	for _, m := range s.messages {
		if text := m.text(); strings.Contains(text, "continued from a previous conversation") {
			cont = text
			break
		}
	}
	if !strings.Contains(cont, "今日已完成") || !strings.Contains(cont, "岗位台账") {
		t.Fatalf("bot continuation missing duty rules:\n%s", cont)
	}
	foundBotPrompt := false
	for _, r := range streamer.takeRequests() {
		if !isCompactRequest(r) || len(r.Messages) == 0 {
			continue
		}
		last := r.Messages[len(r.Messages)-1]
		var text strings.Builder
		for _, b := range last.Content {
			text.WriteString(b.Text)
		}
		got := text.String()
		if strings.Contains(got, "岗位台账") && !strings.Contains(got, "Files and Code Sections") {
			foundBotPrompt = true
		}
	}
	if !foundBotPrompt {
		t.Fatal("compact request did not use bot template")
	}
}
