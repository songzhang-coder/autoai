package agentloop

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
)

const (
	defaultBudgetChars         = 50000
	modelContextWindowDefault  = kernel.DefaultModelContextWindow
	maxOutputTokensForSummary  = 20_000
	compactMaxOutputTokens     = 20_000
	autoCompactBufferTokens    = 13_000
	botSoftTrimRatio           = 0.65
	maxConsecutiveCompactFails = 3
	maxPTLRetries              = 3
	ptlRetryMarker             = "[earlier conversation truncated for compaction retry]"
	clearedToolResultMsg       = "[Old tool result content cleared]"
	truncatedToolResultSuffix  = "\n...[truncated tool result]"
	skillTruncationMarker      = "\n\n[... skill content truncated for compaction; use Read on the skill path if you need the full text]"
	errNotEnoughMessages       = "Not enough messages to compact."
)

type compactOpts struct {
	force  bool
	isAuto bool
	custom string
}

type invokedSkill struct {
	Name    string
	Path    string
	Content string
}

func (s *Session) applyCompactCycle(ctx context.Context, opt compactOpts) (err error) {
	compacted := false
	if s == nil {
		return nil
	}
	// 计数式 microcompact 只在上下文确有空压时执行（force / 到达自动压缩阈值）。
	// 逐轮清空历史 tool_result 会让长任务丢掉证据链，其余情况交给 autocompact 兜底。
	if !opt.force && !s.shouldAutoCompact() {
		return nil
	}
	cleared, changed := microcompact(s.messages)
	if changed {
		s.messages = cleared
		s.forgetClearedReads(s.messages)
		// 压缩没跑或失败时，清理结果也要落库，冷启动才与内存一致。
		defer func() {
			if !compacted {
				_ = s.emitCheckpoint()
			}
		}()
	}
	if !opt.force && s.compactFailures >= maxConsecutiveCompactFails {
		return nil
	}
	if len(s.messages) == 0 {
		if opt.force {
			return fmt.Errorf("%s", errNotEnoughMessages)
		}
		return nil
	}
	_ = s.emitProgress("compacting", "", "")
	out, err := s.compactConversation(ctx, opt)
	if err != nil {
		if !opt.force {
			s.compactFailures++
		}
		return err
	}
	s.compactFailures = 0
	s.lastAPIInputTokens = 0
	s.lastContextUsage = ZeroContextUsage(s.contextRawMaxTokens())
	s.messages = out
	compacted = true
	return s.emitCheckpoint()
}

func (s *Session) shouldAutoCompact() bool {
	if envTruthy(s.config().env, "DISABLE_COMPACT") || envTruthy(s.config().env, "DISABLE_AUTO_COMPACT") {
		return false
	}
	tokens := s.tokenCountWithEstimation(s.budgetedMessages())
	return tokens >= s.autoCompactThreshold()
}

func (s *Session) configuredContextWindow() int {
	win := modelContextWindowDefault
	// AGENTLOOP_CONTEXT_WINDOW 按实际模型窗口设。
	if v := envInt(s.config().env, "AGENTLOOP_CONTEXT_WINDOW"); v > 0 {
		win = v
	}
	return win
}

func (s *Session) contextWindow() int {
	win := s.configuredContextWindow()
	reserved := compactMaxOutputTokens
	if s.outputTokenCap > 0 && s.outputTokenCap < reserved {
		reserved = s.outputTokenCap
	}
	if reserved > maxOutputTokensForSummary {
		reserved = maxOutputTokensForSummary
	}
	return win - reserved
}

// autoCompactCeiling 自动压缩天花板：由会话策略 + 模型窗决定（策略由宿主注入）。
func (s *Session) autoCompactCeiling() int {
	model := s.contextWindow()
	if model <= 0 {
		model = modelContextWindowDefault
	}
	policy := kernel.CompactNormal
	if s != nil {
		policy = s.compactPolicy
	}
	return kernel.CompactAutoCeiling(policy, model)
}

func (s *Session) autoCompactBufferTokens() int {
	if s == nil {
		return autoCompactBufferTokens
	}
	return kernel.AutoCompactBufferTokens(s.CompactPolicy())
}

func (s *Session) autoCompactThreshold() int {
	ceiling := s.autoCompactCeiling()
	th := ceiling - s.autoCompactBufferTokens()
	if th < 1 {
		return ceiling
	}
	return th
}

func (s *Session) toolResultBudgetChars() int {
	if s == nil {
		return defaultBudgetChars
	}
	return kernel.ToolResultBudgetChars(s.CompactPolicy())
}

func (s *Session) budgetedMessages() []Message {
	if s == nil {
		return nil
	}
	return applyToolResultBudget(s.messages, s.toolResultBudgetChars())
}

// softTrimBeforeModel 助手本尊在自动压缩阈值以下、但已进入 soft band 时只清旧工具结果（不跑摘要 LLM）。
func (s *Session) softTrimBeforeModel() {
	if s == nil || s.CompactPolicy() != kernel.CompactBot {
		return
	}
	if s.shouldAutoCompact() {
		return
	}
	th := s.autoCompactThreshold()
	if th < 1 {
		return
	}
	softFloor := int(float64(th) * botSoftTrimRatio)
	if softFloor < 1 {
		softFloor = 1
	}
	if s.tokenCountWithEstimation(s.budgetedMessages()) < softFloor {
		return
	}
	cleared, changed := microcompactWith(s.messages, tools.BotMicrocompactTrigger, tools.BotMicrocompactKeepRecent)
	if !changed {
		return
	}
	s.messages = cleared
	s.forgetClearedReads(s.messages)
	_ = s.emitCheckpoint()
}

// ensureCompactBudget 占用超过自动压缩阈值时强制压缩（Loop 能力）。
// 摘要仍超限：砍头；再超限：只留续接说明并把 fromIndex 推到末尾（与 Cursor 压缩产物同口径）。
func (s *Session) ensureCompactBudget(ctx context.Context) {
	if s == nil || !s.shouldAutoCompact() {
		return
	}
	if err := s.ForceCompact(ctx); err == nil {
		return
	}
	s.messages = shrinkMessagesForCompact(s.budgetedMessages(), s.autoCompactThreshold())
	if estimateMessageTokens(s.messages) > s.autoCompactThreshold() {
		s.messages = []Message{newUserTextMessage(kernel.CompactFallbackNoteFor(s.CompactPolicy()))}
	}
	s.lastAPIInputTokens = 0
	s.lastContextUsage = ZeroContextUsage(s.contextRawMaxTokens())
	_ = s.emitCheckpoint()
}

// ClampToCompactCeiling 占用仍超自动压缩门闩时硬砍；wake 路径在 ForceCompactHard 里调用。
func (s *Session) ClampToCompactCeiling() {
	if s == nil {
		return
	}
	budget := s.autoCompactThreshold()
	if estimateMessageTokens(s.messages) <= budget {
		return
	}
	s.messages = shrinkMessagesForCompact(s.budgetedMessages(), budget)
	if estimateMessageTokens(s.messages) > budget {
		s.messages = []Message{newUserTextMessage(kernel.CompactFallbackNoteFor(s.CompactPolicy()))}
	}
	s.lastAPIInputTokens = 0
	s.lastContextUsage = ZeroContextUsage(s.contextRawMaxTokens())
	_ = s.emitCheckpoint()
}

func (s *Session) tokenCountWithEstimation(messages []Message) int {
	est := estimateMessageTokens(messages)
	if s != nil && s.lastAPIInputTokens > est {
		return s.lastAPIInputTokens
	}
	return est
}

func estimateMessageTokens(messages []Message) int {
	n := 0
	for _, m := range messages {
		for _, b := range m.Message.Content {
			n += roughTokenCount(b.Text)
			n += roughTokenCount(contentString(b.Content))
			n += roughTokenCount(b.Name)
		}
	}
	return int(math.Ceil(float64(n) * 4 / 3))
}

func roughTokenCount(s string) int {
	if s == "" {
		return 0
	}
	return (utf8.RuneCountInString(s) + 3) / 4
}

func applyToolResultBudget(messages []Message, budgetChars int) []Message {
	if budgetChars <= 0 {
		budgetChars = defaultBudgetChars
	}
	out := make([]Message, len(messages))
	copy(out, messages)
	for i, msg := range out {
		changed := false
		blocks := append([]Block(nil), msg.Message.Content...)
		for j, b := range blocks {
			if b.Type != "tool_result" {
				continue
			}
			text := contentString(b.Content)
			if utf8.RuneCountInString(text) <= budgetChars {
				continue
			}
			runes := []rune(text)
			b.Content = string(runes[:budgetChars]) + truncatedToolResultSuffix
			blocks[j] = b
			changed = true
		}
		if changed {
			msg.Message.Content = blocks
			out[i] = msg
		}
	}
	return out
}

// microcompact 按工具条数清空较早的历史 tool_result，只保留最近若干条。
// changed 为 false 时原样返回。
func microcompact(messages []Message) ([]Message, bool) {
	return microcompactWith(messages, tools.MicrocompactTrigger, tools.MicrocompactKeepRecent)
}

func microcompactWith(messages []Message, trigger, keepN int) ([]Message, bool) {
	if trigger < 1 {
		trigger = tools.MicrocompactTrigger
	}
	if keepN < 1 {
		keepN = tools.MicrocompactKeepRecent
	}
	names := toolUseNames(messages)
	ids := compactableToolIDs(messages)
	if len(ids) < trigger {
		return messages, false
	}
	keepSet := map[string]struct{}{}
	start := len(ids) - keepN
	if start < 0 {
		start = 0
	}
	for _, id := range ids[start:] {
		keepSet[id] = struct{}{}
	}
	out := clearToolResults(messages, names, keepSet)
	for i := range out {
		if !sameToolResults(out[i], messages[i]) {
			return out, true
		}
	}
	return messages, false
}

func sameToolResults(a, b Message) bool {
	if len(a.Message.Content) != len(b.Message.Content) {
		return false
	}
	for i := range a.Message.Content {
		if a.Message.Content[i].Type == "tool_result" && contentString(a.Message.Content[i].Content) != contentString(b.Message.Content[i].Content) {
			return false
		}
	}
	return true
}

func clearToolResults(messages []Message, names map[string]string, keepSet map[string]struct{}) []Message {
	out := make([]Message, len(messages))
	copy(out, messages)
	for i, msg := range out {
		changed := false
		blocks := append([]Block(nil), msg.Message.Content...)
		for j, b := range blocks {
			if b.Type != "tool_result" {
				continue
			}
			if _, keep := keepSet[b.ToolUseID]; keep {
				continue
			}
			if !isCompactableTool(names[b.ToolUseID]) {
				continue
			}
			text := contentString(b.Content)
			if text == clearedToolResultMsg {
				continue
			}
			if utf8.RuneCountInString(text) < 400 {
				continue
			}
			b.Content = clearedToolResultMsg
			b.Images = nil
			blocks[j] = b
			changed = true
		}
		if changed {
			msg.Message.Content = blocks
			out[i] = msg
		}
	}
	return out
}

func compactableToolIDs(messages []Message) []string {
	var ids []string
	for _, m := range messages {
		for _, b := range m.Message.Content {
			if b.Type == "tool_use" && isCompactableTool(b.Name) {
				ids = append(ids, b.ID)
			}
		}
	}
	return ids
}

func isCompactableTool(name string) bool {
	switch name {
	case "Read", "Bash", "Grep", "Glob", "WebSearch", "WebFetch", "Edit", "Write", "NotebookEdit":
		return true
	default:
		return false
	}
}

func toolUseNames(messages []Message) map[string]string {
	names := map[string]string{}
	for _, m := range messages {
		for _, b := range m.Message.Content {
			if b.Type == "tool_use" && b.ID != "" {
				names[b.ID] = b.Name
			}
		}
	}
	return names
}

// forgetClearedReads 在 Read 结果内容被清空或被预算截断后丢弃对应路径的去重记录：
// 否则模型再次读同一路径会拿到 FileUnchangedStub，而它引用的 tool_result 已不在上下文里（或已被截短）。
func (s *Session) forgetClearedReads(messages []Message) {
	if s == nil || s.readFiles == nil {
		return
	}
	names := toolUseNames(messages)
	for _, m := range messages {
		for _, b := range m.Message.Content {
			if b.Type != "tool_result" || b.ToolUseID == "" {
				continue
			}
			if names[b.ToolUseID] != "Read" {
				continue
			}
			text := contentString(b.Content)
			if text != clearedToolResultMsg && !strings.HasSuffix(text, truncatedToolResultSuffix) {
				continue
			}
			s.readFiles.ForgetToolUse(b.ToolUseID)
		}
	}
}

func (s *Session) compactConversation(ctx context.Context, opt compactOpts) ([]Message, error) {
	messages := s.messages
	toSummarize := applyToolResultBudget(messages, s.toolResultBudgetChars())
	// 摘要请求本身也占窗口：先按估算裁到阈值内，再调模型。
	toSummarize = shrinkMessagesForCompact(toSummarize, s.autoCompactThreshold())
	policy := s.CompactPolicy()
	custom := opt.custom
	if policy == kernel.CompactBot {
		custom = kernel.MergeCompactCustom(custom, s.readDutyLedger(ctx))
	}
	var summary string
	for attempt := 0; ; attempt++ {
		text, err := s.streamCompactSummary(ctx, toSummarize, policy, custom)
		if err == nil && strings.TrimSpace(text) != "" {
			summary = text
			break
		}
		if err != nil && !isPromptTooLong(err) {
			return nil, err
		}
		if attempt >= maxPTLRetries {
			return nil, fmt.Errorf("prompt_too_long")
		}
		next := truncateHeadForPTLRetry(toSummarize)
		if next == nil {
			return nil, fmt.Errorf("prompt_too_long")
		}
		toSummarize = next
	}
	if policy == kernel.CompactBot {
		s.persistDutyLedger(ctx, summary)
		_ = s.updateConfig(func(c *runtimeConfig) error {
			s.refreshBotMemory(c)
			return nil
		})
	}
	snap := s.readFiles.Snapshot()
	s.readFiles.Clear()
	boundary := newSystemMessage("Conversation compacted")
	summaryMsg := newUserTextMessage(getCompactUserSummaryMessage(policy, summary, opt.isAuto))
	restored := restorePostCompact(ctx, s.desktop, snap, messages)
	skillMsg, kept := s.restoreInvokedSkills()
	s.invokedSkills = kept
	out := []Message{boundary, summaryMsg}
	out = append(out, restored...)
	out = append(out, skillMsg...)
	if s.desktop != nil {
		for _, f := range snap {
			raw, info, err := s.desktop.Read(ctx, f.Path)
			if err != nil || info.IsDir {
				continue
			}
			text := string(raw)
			lines := strings.Split(text, "\n")
			partial := len(lines) > 2000
			if partial {
				text = strings.Join(lines[:2000], "\n")
			}
			s.readFiles.RememberRead(f.Path, info.ModTime, 1, 2000, text, partial)
		}
	}
	return out, nil
}

func isPromptTooLong(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, llm.ErrPromptTooLong) {
		return true
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "prompt_too_long") || strings.Contains(lower, "context_length") {
		return true
	}
	if strings.Contains(lower, "context window") && strings.Contains(lower, "exceed") {
		return true
	}
	if strings.Contains(lower, "exceed") && strings.Contains(lower, "max length") {
		return true
	}
	return strings.Contains(lower, "prompt exceeds")
}

// shrinkMessagesForCompact 按粗估把待摘要消息裁到 tokenBudget 以内，避免摘要请求一上来就超窗。
// ACP 灌库常见大量无 RoundID 的 user/tool_result：按 round 砍不动时改按条数砍头。
func shrinkMessagesForCompact(messages []Message, tokenBudget int) []Message {
	if tokenBudget <= 0 || len(messages) == 0 {
		return messages
	}
	out := messages
	for estimateMessageTokens(out) > tokenBudget {
		next := truncateHeadForPTLRetry(out)
		if next != nil {
			out = next
			continue
		}
		if len(out) < 2 {
			return out
		}
		drop := len(out) / 5
		if drop < 1 {
			drop = 1
		}
		if drop >= len(out) {
			drop = len(out) - 1
		}
		out = out[drop:]
	}
	return out
}

func (s *Session) streamCompactSummary(ctx context.Context, messages []Message, policy kernel.CompactPolicy, custom string) (string, error) {
	cfg := s.config()
	if cfg.streamer == nil {
		return "", fmt.Errorf("compact streamer is nil")
	}
	llmMsgs := messagesToLLM(messages)
	llmMsgs = append(llmMsgs, llm.Message{
		Role:    "user",
		Content: []llm.Block{{Type: "text", Text: getCompactPrompt(policy, custom)}},
	})
	req := llm.StreamRequest{
		Model:     cfg.model,
		Messages:  llmMsgs,
		MaxTokens: compactMaxOutputTokens,
	}
	ch, err := cfg.streamer.Stream(ctx, req)
	if err != nil {
		return "", err
	}
	var text strings.Builder
	for ev := range ch {
		if ev.Kind == "error" && ev.Err != nil {
			return "", ev.Err
		}
		if ev.Kind == "text_delta" {
			text.WriteString(ev.Text)
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return strings.TrimSpace(text.String()), nil
}

func messagesToLLM(messages []Message) []llm.Message {
	out := make([]llm.Message, 0, len(messages))
	for _, m := range messages {
		if m.Type == "system" {
			continue
		}
		// resume 空调度气泡只给 UI，不进模型。
		if m.Message.Role == "user" && userMessageEmptyForLLM(m) {
			continue
		}
		lm := llm.Message{Role: m.Message.Role}
		for _, b := range m.Message.Content {
			input := b.Input
			if b.Type == "tool_use" {
				input = tools.FlattenMCPEnvelope(input)
			}
			lb := llm.Block{
				Type: b.Type, Text: b.Text, ID: b.ID, Name: b.Name, Input: input,
				ToolUseID: b.ToolUseID, IsError: b.IsError,
			}
			if b.Type == "tool_result" {
				lb.Content = toolResultText(b)
			}
			if len(b.Images) > 0 {
				lb.Images = make([]llm.Image, 0, len(b.Images))
				for _, img := range b.Images {
					lb.Images = append(lb.Images, llm.Image{MIME: img.MIME, Base64: img.Base64})
				}
			}
			lm.Content = append(lm.Content, lb)
		}
		out = append(out, lm)
	}
	return coalesceToolRounds(out)
}

// userMessageEmptyForLLM 无文本、无图、无 tool_result 的 user，只作 UI 调度标识。
func userMessageEmptyForLLM(m Message) bool {
	if m.Message.Role != "user" {
		return false
	}
	for _, b := range m.Message.Content {
		switch b.Type {
		case "tool_result":
			return false
		case "text", "":
			if strings.TrimSpace(b.Text) != "" || len(b.Images) > 0 {
				return false
			}
		default:
			if len(b.Images) > 0 || strings.TrimSpace(b.Text) != "" || b.ToolUseID != "" {
				return false
			}
		}
	}
	return true
}

// coalesceToolRounds 把同一轮的 assistant 消息并回一条，并补齐 / 过滤 tool 结果。
//
// 前端/回放里一条 tool_use 占一个 tool_call 行（会话历史重建后就是多条 assistant 消息），
// 但 OpenAI / DeepSeek 要求：
//  1. 带 tool_calls 的 assistant 后面紧跟每个 id 的 tool 消息；
//  2. role=tool 必须紧跟在带 tool_calls 的 assistant 之后。
//
// 并行工具被中断或流式分片时，常见交错形态是：
//
//	tool_use A → tool_use B → result A →（新一轮 thinking/tool_use）→ result B
//
// 若把迟到的 result B 挂到下一轮 assistant 后，就会 400：
// "Messages with role 'tool' must be a response to a preceding message with 'tool_calls'"。
// 这里只收下属于本轮 pending 的 result；缺的补错误结果；对不上的孤儿直接丢弃。
func coalesceToolRounds(in []llm.Message) []llm.Message {
	out := make([]llm.Message, 0, len(in))
	for i := 0; i < len(in); {
		msg := in[i]
		if msg.Role != "assistant" {
			// 没有挂在 tool_calls 后的 tool 结果都是孤儿，发出去必 400。
			if hasToolResult(msg) {
				i++
				continue
			}
			out = append(out, msg)
			i++
			continue
		}
		merged := llm.Message{Role: "assistant"}
		for i < len(in) && in[i].Role == "assistant" {
			merged.Content = append(merged.Content, in[i].Content...)
			i++
		}
		// 同一 id 重复 tool_use 会让 API 看到 N 个 tool_calls 却只有 1 条 tool 回执。
		merged.Content = dedupeToolUseBlocks(merged.Content)
		out = append(out, merged)
		pending := toolUseIDs(merged)
		if len(pending) == 0 {
			continue
		}
		for i < len(in) && hasToolResult(in[i]) {
			kept := filterToolResults(in[i], pending)
			for _, id := range toolResultIDs(kept) {
				delete(pending, id)
			}
			if len(kept.Content) > 0 {
				out = append(out, kept)
			}
			i++
			if len(pending) == 0 {
				break
			}
		}
		for _, id := range missingToolResultIDs(merged, pending) {
			out = append(out, llm.Message{
				Role: "user",
				Content: []llm.Block{{
					Type:      "tool_result",
					ToolUseID: id,
					Content:   sealedToolResultMsg,
					IsError:   true,
				}},
			})
		}
	}
	return out
}

const sealedToolResultMsg = "Tool call did not complete; no result was recorded."

// sealMissingToolResults 在会话消息层补齐「有 tool_use、无 tool_result」的缺口。
// 业务逻辑：部署重启 / 用户改口打断时，tool_use 已落库但 failOpenTools 没跑完，
// 历史里会留下悬空 tool_call；下一轮用户话会直接跟在后面。出站 coalesce 能挡 400，
// 这里先把缺口写回内存，避免同进程内其它读 messages 的路径再踩一次。
func sealMissingToolResults(in []Message, reason string) []Message {
	if reason == "" {
		reason = sealedToolResultMsg
	}
	out := make([]Message, 0, len(in)+4)
	for i := 0; i < len(in); {
		msg := in[i]
		if !isAssistantMessage(msg) {
			out = append(out, msg)
			i++
			continue
		}
		pending := map[string]struct{}{}
		var order []string
		for i < len(in) && isAssistantMessage(in[i]) {
			out = append(out, in[i])
			for _, b := range in[i].Message.Content {
				if b.Type != "tool_use" || b.ID == "" {
					continue
				}
				if _, ok := pending[b.ID]; ok {
					continue
				}
				pending[b.ID] = struct{}{}
				order = append(order, b.ID)
			}
			i++
		}
		for i < len(in) && messageHasToolResult(in[i]) {
			for _, b := range in[i].Message.Content {
				if b.Type == "tool_result" && b.ToolUseID != "" {
					delete(pending, b.ToolUseID)
				}
			}
			out = append(out, in[i])
			i++
		}
		for _, id := range order {
			if _, ok := pending[id]; !ok {
				continue
			}
			out = append(out, newToolResultMessage(id, reason, true, nil, 0))
			delete(pending, id)
		}
	}
	return out
}

func isAssistantMessage(m Message) bool {
	if m.Message.Role == "assistant" {
		return true
	}
	return m.Type == "assistant"
}

func messageHasToolResult(m Message) bool {
	for _, b := range m.Message.Content {
		if b.Type == "tool_result" {
			return true
		}
	}
	return false
}

// dedupeToolUseBlocks 同一 assistant 里按 id 去重 tool_use，保留首次出现。
func dedupeToolUseBlocks(in []llm.Block) []llm.Block {
	seen := map[string]struct{}{}
	out := make([]llm.Block, 0, len(in))
	for _, b := range in {
		if b.Type == "tool_use" {
			if b.ID == "" {
				continue
			}
			if _, ok := seen[b.ID]; ok {
				continue
			}
			seen[b.ID] = struct{}{}
		}
		out = append(out, b)
	}
	return out
}

// filterToolResults 只保留属于本轮 pending tool_use 的 result 块。
func filterToolResults(m llm.Message, pending map[string]struct{}) llm.Message {
	out := llm.Message{Role: m.Role}
	for _, b := range m.Content {
		if b.Type != "tool_result" {
			continue
		}
		if _, ok := pending[b.ToolUseID]; !ok {
			continue
		}
		out.Content = append(out.Content, b)
	}
	return out
}

func toolUseIDs(m llm.Message) map[string]struct{} {
	out := map[string]struct{}{}
	for _, b := range m.Content {
		if b.Type == "tool_use" && b.ID != "" {
			out[b.ID] = struct{}{}
		}
	}
	return out
}

func toolResultIDs(m llm.Message) []string {
	var out []string
	for _, b := range m.Content {
		if b.Type == "tool_result" && b.ToolUseID != "" {
			out = append(out, b.ToolUseID)
		}
	}
	return out
}

func hasToolResult(m llm.Message) bool {
	for _, b := range m.Content {
		if b.Type == "tool_result" {
			return true
		}
	}
	return false
}

// missingToolResultIDs 按原顺序返回没有结果的 tool_use id，保证补出来的 tool 消息顺序稳定。
func missingToolResultIDs(m llm.Message, pending map[string]struct{}) []string {
	var out []string
	seen := map[string]struct{}{}
	for _, b := range m.Content {
		if b.Type != "tool_use" || b.ID == "" {
			continue
		}
		if _, ok := pending[b.ID]; !ok {
			continue
		}
		if _, dup := seen[b.ID]; dup {
			continue
		}
		seen[b.ID] = struct{}{}
		out = append(out, b.ID)
	}
	return out
}

func groupMessagesByAPIRound(messages []Message) [][]Message {
	var groups [][]Message
	var current []Message
	lastRound := ""
	for _, msg := range messages {
		round := msg.RoundID
		if round == "" {
			round = msg.UUID
		}
		if msg.Type == "assistant" && round != lastRound && len(current) > 0 {
			groups = append(groups, current)
			current = []Message{msg}
		} else {
			current = append(current, msg)
		}
		if msg.Type == "assistant" {
			lastRound = round
		}
	}
	if len(current) > 0 {
		groups = append(groups, current)
	}
	return groups
}

func truncateHeadForPTLRetry(messages []Message) []Message {
	input := messages
	if len(input) > 0 && input[0].Type == "user" && strings.TrimSpace(input[0].text()) == ptlRetryMarker {
		input = input[1:]
	}
	groups := groupMessagesByAPIRound(input)
	if len(groups) < 2 {
		return nil
	}
	dropCount := int(math.Max(1, math.Floor(float64(len(groups))*0.2)))
	if dropCount > len(groups)-1 {
		dropCount = len(groups) - 1
	}
	if dropCount < 1 {
		return nil
	}
	var sliced []Message
	for _, g := range groups[dropCount:] {
		sliced = append(sliced, g...)
	}
	if len(sliced) > 0 && sliced[0].Type == "assistant" {
		marker := newUserTextMessage(ptlRetryMarker)
		return append([]Message{marker}, sliced...)
	}
	return sliced
}

func restorePostCompact(ctx context.Context, desk desktop.Executor, files []tools.ReadFileEntry, preserved []Message) []Message {
	if len(files) == 0 || desk == nil {
		return nil
	}
	preservedPaths := collectReadToolFilePaths(preserved)
	var b strings.Builder
	b.WriteString("Restored after compact (recently read files still current):\n")
	used := 0
	n := 0
	for _, f := range files {
		if f.Path == "" || shouldExcludeFromPostCompactRestore(f.Path) {
			continue
		}
		if _, ok := preservedPaths[filepath.Clean(f.Path)]; ok {
			continue
		}
		raw, _, err := desk.Read(ctx, f.Path)
		if err != nil {
			continue
		}
		text := truncateToTokens(string(raw), tools.PostCompactMaxTokensPerFile)
		cost := roughTokenCount(text)
		if used+cost > tools.PostCompactTokenBudget {
			continue
		}
		fmt.Fprintf(&b, "\n# %s\n%s\n", f.Path, text)
		used += cost
		n++
		if n >= tools.PostCompactMaxFiles {
			break
		}
	}
	if n == 0 {
		return nil
	}
	return []Message{newUserTextMessage(b.String())}
}

func collectReadToolFilePaths(messages []Message) map[string]struct{} {
	stubIDs := map[string]struct{}{}
	for _, m := range messages {
		for _, b := range m.Message.Content {
			if b.Type == "tool_result" && strings.HasPrefix(contentString(b.Content), tools.FileUnchangedStub) {
				stubIDs[b.ToolUseID] = struct{}{}
			}
		}
	}
	paths := map[string]struct{}{}
	for _, m := range messages {
		for _, b := range m.Message.Content {
			if b.Type != "tool_use" || b.Name != "Read" || b.Input == nil {
				continue
			}
			if _, stub := stubIDs[b.ID]; stub {
				continue
			}
			if p, _ := b.Input["file_path"].(string); strings.TrimSpace(p) != "" {
				paths[filepath.Clean(strings.TrimSpace(p))] = struct{}{}
			}
			if p, _ := b.Input["path"].(string); strings.TrimSpace(p) != "" {
				paths[filepath.Clean(strings.TrimSpace(p))] = struct{}{}
			}
		}
	}
	return paths
}

func shouldExcludeFromPostCompactRestore(filename string) bool {
	base := strings.ToLower(filepath.Base(filename))
	switch base {
	case "claude.md", "agent.md", "agents.md", "readme.md", "memory.md":
		return true
	}
	return false
}

func truncateToTokens(content string, maxTokens int) string {
	if roughTokenCount(content) <= maxTokens {
		return content
	}
	charBudget := maxTokens*4 - len(skillTruncationMarker)
	if charBudget < 0 {
		charBudget = maxTokens * 4
	}
	runes := []rune(content)
	if len(runes) > charBudget {
		return string(runes[:charBudget]) + skillTruncationMarker
	}
	return content
}

// restoreInvokedSkills 按技能名去重（保留最新一次），再套 per-skill / total token 预算。
// 返回灌回消息与收敛后的账本（压缩成功后写回 s.invokedSkills）。
func (s *Session) restoreInvokedSkills() (msgs []Message, kept []invokedSkill) {
	if s == nil || len(s.invokedSkills) == 0 {
		return nil, nil
	}
	used := 0
	seen := map[string]struct{}{}
	var parts []string
	for i := len(s.invokedSkills) - 1; i >= 0; i-- {
		sk := s.invokedSkills[i]
		key := strings.ToLower(strings.TrimSpace(sk.Name))
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		body := truncateToTokens(sk.Content, tools.PostCompactMaxTokensPerSkill)
		cost := roughTokenCount(body)
		if used+cost > tools.PostCompactSkillsTokenBudget {
			continue
		}
		seen[key] = struct{}{}
		used += cost
		kept = append(kept, invokedSkill{Name: sk.Name, Path: sk.Path, Content: body})
		parts = append(parts, fmt.Sprintf("# skill %s (%s)\n%s", sk.Name, sk.Path, body))
	}
	if len(parts) == 0 {
		return nil, nil
	}
	// kept 目前是新→旧；账本存旧→新，与 rememberSkill 追加序一致。
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	msg := newUserTextMessage("Restored invoked skills after compact:\n\n" + strings.Join(parts, "\n\n"))
	msg.IsMeta = true
	return []Message{msg}, kept
}

// rememberSkill 按技能名登记：同名更新正文并移到末尾（最近用过），每种技能只留一份。
func (s *Session) rememberSkill(name, path, content string) {
	if s == nil {
		return
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	key := strings.ToLower(name)
	for i, sk := range s.invokedSkills {
		if strings.ToLower(strings.TrimSpace(sk.Name)) != key {
			continue
		}
		sk.Name = name
		sk.Path = path
		sk.Content = content
		s.invokedSkills = append(append(s.invokedSkills[:i:i], s.invokedSkills[i+1:]...), sk)
		return
	}
	s.invokedSkills = append(s.invokedSkills, invokedSkill{Name: name, Path: path, Content: content})
}

func contentString(v any) string {
	s, _ := v.(string)
	return s
}

func envTruthy(env map[string]string, key string) bool {
	v := ""
	if env != nil {
		v = strings.TrimSpace(env[key])
	}
	if v == "" {
		v = strings.TrimSpace(os.Getenv(key))
	}
	switch strings.ToLower(v) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func envInt(env map[string]string, key string) int {
	v := ""
	if env != nil {
		v = strings.TrimSpace(env[key])
	}
	if v == "" {
		v = strings.TrimSpace(os.Getenv(key))
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0
	}
	return n
}
