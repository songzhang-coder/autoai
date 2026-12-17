package channel

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"autoai/agent/internal/common/wsx"
	"autoai/agent/internal/kernel"

	"github.com/google/uuid"
)

// Cursor ACP 多数版本不上报 usage_update：占用按本回合文本增量估算；
// 回落只发生在产品真压（MaybeCompress /compact → resetACPContextUsage）。
// 圆环上限与本尊压缩门闩一致：kernel.BotCompactTokens。

// acpSessionUsageState 累计 Cursor ACP 会话的估算 token 与实测耗时。
// inputTokens/outputTokens 是会话流入总量（只增，供用量趋势）；
// contextUsedTokens 是当前上下文占用（真压后归零，供占用率展示）。
type acpSessionUsageState struct {
	inputTokens      int
	outputTokens     int
	activeDurationMs int
	apiDurationMs    int
	toolDurationMs   int
	// contextUsedTokens 当前上下文占用；settledTokens 上次结算时的累计流入量。
	contextUsedTokens int
	settledTokens     int
}

// acpActiveTool 跟踪进行中的 Cursor ACP 工具调用，供耗时展示与 toolDurationMs 拆分。
type acpActiveTool struct {
	startedAt  time.Time
	toolName   string
	outputTail string
}

// beginACPPrompt 标记 Cursor ACP 本轮 prompt 起始时间，并清零本轮工具耗时计数。
// seedUsage 来自 DB 解析的 sessionUsage；仅在本进程尚未累计过时灌入，避免与落库权威分叉。
func (m *Manager) beginACPPrompt(sessionID string, seedUsage map[string]any) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopACPToolProgressTickerLocked(sessionID)
	ts := m.turnState(sessionID)
	ts.TerminalEmitted = false
	ts.PromptStartedAt = time.Now()
	delete(m.promptAssistantText, sessionID)
	ts.ActiveTools = make(map[string]*acpActiveTool)
	ts.TurnToolDurationMs = 0
	ts.PromptModelTurns = 0
	ts.MaxTurnsHit = false
	ts.CompactContinueHit = false
	ts.PromptBeat = ""
	ts.ChannelReplyOK = false
	ts.SteerReplayText = ""
	ts.SteerSeenModel = false
	st := m.ensureACPUsageStateLocked(sessionID)
	if st.inputTokens == 0 && st.outputTokens == 0 && st.activeDurationMs == 0 {
		seedACPUsageStateLocked(st, seedUsage)
	}
}

// seedACPUsageStateLocked 用 DB sessionUsage 初始化内存累计（调用方已持锁）。
func seedACPUsageStateLocked(st *acpSessionUsageState, seed map[string]any) {
	if st == nil || seed == nil {
		return
	}
	st.inputTokens = intFromUsageAny(seed["inputTokens"])
	st.outputTokens = intFromUsageAny(seed["outputTokens"])
	if st.inputTokens == 0 && st.outputTokens == 0 {
		total := intFromUsageAny(seed["totalTokens"])
		if total > 0 {
			st.outputTokens = total
		}
	}
	st.activeDurationMs = intFromUsageAny(seed["activeDurationMs"])
	st.apiDurationMs = intFromUsageAny(seed["apiDurationMs"])
	st.toolDurationMs = intFromUsageAny(seed["toolDurationMs"])
	st.settledTokens = st.inputTokens + st.outputTokens
	if _, ok := seed["contextUsedTokens"]; ok {
		st.contextUsedTokens = intFromUsageAny(seed["contextUsedTokens"])
		return
	}
	// 无落库占用时从 0 起算：累计流入 ≠ 占用，不拿流入量冒充。
	st.contextUsedTokens = 0
}

// settleACPContextUsageLocked 把本轮新增流入记入当前占用（调用方已持锁）。
// 占用回落只由 resetACPContextUsage（真压）完成。
func settleACPContextUsageLocked(st *acpSessionUsageState) {
	if st == nil {
		return
	}
	total := st.inputTokens + st.outputTokens
	delta := total - st.settledTokens
	st.settledTokens = total
	if delta < 0 {
		delta = 0
	}
	st.contextUsedTokens += delta
}

func intFromUsageAny(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	default:
		return 0
	}
}

// addACPUsageText 按字符估算把文本计入 input/output token（与仓内 chars/4 口径一致）。
func (m *Manager) addACPUsageText(sessionID string, text string, asOutput bool) {
	if asOutput {
		m.addACPUsageTokens(sessionID, 0, estimateACPTokens(text))
		return
	}
	m.addACPUsageTokens(sessionID, estimateACPTokens(text), 0)
}

// addACPUsageTokens 累加会话估算 input/output token。
func (m *Manager) addACPUsageTokens(sessionID string, inputDelta, outputDelta int) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" || (inputDelta <= 0 && outputDelta <= 0) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.ensureACPUsageStateLocked(sessionID)
	if inputDelta > 0 {
		st.inputTokens += inputDelta
	}
	if outputDelta > 0 {
		st.outputTokens += outputDelta
	}
}

// acpSessionUsageSnapshot 返回当前累计 sessionUsage（不结算本轮耗时）。
func (m *Manager) acpSessionUsageSnapshot(sessionID string) map[string]any {
	if m == nil {
		return nil
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return snapshotACPSessionUsage(m.acpSessionUsage[sessionID])
}

// markACPToolStarted 记录工具开始时刻，用于拆分 toolDurationMs 与 UI 耗时展示。
// 新工具波（ActiveTools 从空到非空）计一次模型轮次；超过 MaxPromptTurns 则 compact 续跑。
// 返回 true：新建工具或展示名变更，调用方应推 turn.progress executing_tools。
func (m *Manager) markACPToolStarted(sessionID, toolCallID, toolName string) bool {
	if m == nil {
		return false
	}
	sessionID = NormalizeSessionID(sessionID)
	toolCallID = strings.TrimSpace(toolCallID)
	toolName = strings.TrimSpace(toolName)
	if sessionID == "" || toolCallID == "" {
		return false
	}
	if toolName == "" {
		toolName = "Tool"
	}
	hitCompact := false
	announce := false
	m.mu.Lock()
	ts := m.turnState(sessionID)
	if ts.ActiveTools == nil {
		ts.ActiveTools = make(map[string]*acpActiveTool)
	}
	if existing, ok := ts.ActiveTools[toolCallID]; ok && existing != nil {
		next := acpPreferToolName(existing.toolName, toolName)
		announce = next != "" && next != existing.toolName
		existing.toolName = next
		m.mu.Unlock()
		return announce
	}
	if len(ts.ActiveTools) == 0 {
		ts.PromptModelTurns++
		if ts.PromptModelTurns > kernel.MaxPromptTurns {
			ts.CompactContinueHit = true
			hitCompact = true
		}
	}
	ts.ActiveTools[toolCallID] = &acpActiveTool{
		startedAt: time.Now(),
		toolName:  toolName,
	}
	announce = true
	m.mu.Unlock()
	if hitCompact {
		m.cancelActivePrompt(sessionID, "compact_continue")
	}
	return announce
}

// acpActiveToolName 返回进行中工具已记录的展示名。
func (m *Manager) acpActiveToolName(sessionID, toolCallID string) string {
	if m == nil {
		return ""
	}
	sessionID = NormalizeSessionID(sessionID)
	toolCallID = strings.TrimSpace(toolCallID)
	if sessionID == "" || toolCallID == "" {
		return ""
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	ts := m.turnStreams[sessionID]
	if ts == nil || ts.ActiveTools == nil {
		return ""
	}
	tool := ts.ActiveTools[toolCallID]
	if tool == nil {
		return ""
	}
	return strings.TrimSpace(tool.toolName)
}

// updateACPToolProgress 刷新进行中工具的展示名与输出尾（供 1Hz tick 推送）。
func (m *Manager) updateACPToolProgress(sessionID, toolCallID, toolName, outputTail string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	toolCallID = strings.TrimSpace(toolCallID)
	if sessionID == "" || toolCallID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := m.turnStreams[sessionID]
	if ts == nil || ts.ActiveTools == nil {
		return
	}
	tool := ts.ActiveTools[toolCallID]
	if tool == nil {
		return
	}
	if name := strings.TrimSpace(toolName); name != "" {
		tool.toolName = acpPreferToolName(tool.toolName, name)
	}
	tool.outputTail = outputTail
}

// acpToolElapsedSeconds 返回进行中工具的已运行秒数；未知则 0。
func (m *Manager) acpToolElapsedSeconds(sessionID, toolCallID string) int {
	if m == nil {
		return 0
	}
	sessionID = NormalizeSessionID(sessionID)
	toolCallID = strings.TrimSpace(toolCallID)
	if sessionID == "" || toolCallID == "" {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	ts := m.turnStreams[sessionID]
	if ts == nil || ts.ActiveTools == nil {
		return 0
	}
	tool := ts.ActiveTools[toolCallID]
	if tool == nil || tool.startedAt.IsZero() {
		return 0
	}
	sec := int(time.Since(tool.startedAt).Seconds())
	if sec < 0 {
		return 0
	}
	return sec
}

// finishACPTool 把单次工具墙钟耗时累加到会话与本轮 toolDurationMs，返回墙钟毫秒供落库与 UI。
func (m *Manager) finishACPTool(sessionID, toolCallID string) int {
	if m == nil {
		return 0
	}
	sessionID = NormalizeSessionID(sessionID)
	toolCallID = strings.TrimSpace(toolCallID)
	if sessionID == "" || toolCallID == "" {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := m.turnStreams[sessionID]
	if ts == nil || ts.ActiveTools == nil {
		return 0
	}
	tool, ok := ts.ActiveTools[toolCallID]
	if !ok || tool == nil {
		return 0
	}
	delete(ts.ActiveTools, toolCallID)
	elapsedMs := int(time.Since(tool.startedAt).Milliseconds())
	if elapsedMs < 0 {
		elapsedMs = 0
	}
	st := m.ensureACPUsageStateLocked(sessionID)
	st.toolDurationMs += elapsedMs
	ts.TurnToolDurationMs += elapsedMs
	if len(ts.ActiveTools) == 0 {
		m.stopACPToolProgressTickerLocked(sessionID)
	}
	return elapsedMs
}

// acpToolStartedAtRFC 返回进行中工具的 startedAt（RFC3339Nano）；未知则空串。
func (m *Manager) acpToolStartedAtRFC(sessionID, toolCallID string) string {
	if m == nil {
		return ""
	}
	sessionID = NormalizeSessionID(sessionID)
	toolCallID = strings.TrimSpace(toolCallID)
	if sessionID == "" || toolCallID == "" {
		return ""
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	ts := m.turnStreams[sessionID]
	if ts == nil || ts.ActiveTools == nil {
		return ""
	}
	tool := ts.ActiveTools[toolCallID]
	if tool == nil || tool.startedAt.IsZero() {
		return ""
	}
	return tool.startedAt.UTC().Format(time.RFC3339Nano)
}

// ensureACPToolProgressTicker 为会话启动 1Hz tool.progress 推送（Cursor ACP 无内置 bash 进度）。
func (m *Manager) ensureACPToolProgressTicker(sessionID, userID string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	userID = strings.TrimSpace(userID)
	if sessionID == "" {
		return
	}
	m.mu.Lock()
	ts := m.turnState(sessionID)
	if ts.ToolTickerCancel != nil {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ts.ToolTickerCancel = cancel
	m.mu.Unlock()
	go m.runACPToolProgressTicker(ctx, sessionID, userID)
}

func (m *Manager) stopACPToolProgressTicker(sessionID string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopACPToolProgressTickerLocked(sessionID)
}

func (m *Manager) stopACPToolProgressTickerLocked(sessionID string) {
	ts := m.turnStreams[sessionID]
	if ts == nil || ts.ToolTickerCancel == nil {
		return
	}
	ts.ToolTickerCancel()
	ts.ToolTickerCancel = nil
}

type acpToolProgressSnapshot struct {
	toolCallID string
	toolName   string
	outputTail string
	elapsedSec int
}

func (m *Manager) snapshotACPActiveTools(sessionID string) []acpToolProgressSnapshot {
	if m == nil {
		return nil
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.RLock()
	defer m.mu.RUnlock()
	ts := m.turnStreams[sessionID]
	if ts == nil || len(ts.ActiveTools) == 0 {
		return nil
	}
	slots := ts.ActiveTools
	now := time.Now()
	out := make([]acpToolProgressSnapshot, 0, len(slots))
	for id, tool := range slots {
		if tool == nil {
			continue
		}
		sec := int(now.Sub(tool.startedAt).Seconds())
		if sec < 0 {
			sec = 0
		}
		name := tool.toolName
		if name == "" {
			name = "Tool"
		}
		out = append(out, acpToolProgressSnapshot{
			toolCallID: id,
			toolName:   name,
			outputTail: tool.outputTail,
			elapsedSec: sec,
		})
	}
	return out
}

func (m *Manager) runACPToolProgressTicker(ctx context.Context, sessionID, userID string) {
	defer m.stopACPToolProgressTicker(sessionID)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			snaps := m.snapshotACPActiveTools(sessionID)
			if len(snaps) == 0 {
				return
			}
			for _, snap := range snaps {
				env := wsx.Envelope{
					ProtocolVersion: wsx.ProtocolVersion,
					EventID:         uuid.NewString(),
					SessionID:       sessionID,
					RunID:           "main",
					Seq:             m.nextSeq(sessionID),
					Timestamp:       time.Now().UTC(),
					OwnerUserID:     userID,
					Kind:            "delta",
					Type:            "tool.progress",
					Data: map[string]any{
						"toolUseId":          snap.toolCallID,
						"toolName":           snap.toolName,
						"elapsedTimeSeconds": snap.elapsedSec,
						"totalLines":         acpOutputLineCount(snap.outputTail),
						"outputTail":         snap.outputTail,
					},
				}
				_ = m.pushEnvelope(sessionID, env)
			}
		}
	}
}

// acpOutputLineCount 估算输出尾行数，供工具行进度展示。
func acpOutputLineCount(text string) int {
	text = strings.TrimRight(text, "\n")
	if strings.TrimSpace(text) == "" {
		return 0
	}
	return strings.Count(text, "\n") + 1
}

// commitACPPromptUsage 结算本轮墙钟耗时，返回会话累计 sessionUsage 快照。
func (m *Manager) commitACPPromptUsage(sessionID string) map[string]any {
	if m == nil {
		return nil
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.ensureACPUsageStateLocked(sessionID)
	ts := m.turnStreams[sessionID]
	if ts != nil && !ts.PromptStartedAt.IsZero() {
		elapsed := int(time.Since(ts.PromptStartedAt).Milliseconds())
		if elapsed < 0 {
			elapsed = 0
		}
		turnToolMs := ts.TurnToolDurationMs
		if turnToolMs < 0 {
			turnToolMs = 0
		}
		if turnToolMs > elapsed {
			turnToolMs = elapsed
		}
		st.activeDurationMs += elapsed
		st.apiDurationMs += elapsed - turnToolMs
		ts.PromptStartedAt = time.Time{}
	}
	if ts != nil {
		ts.ActiveTools = nil
		ts.TurnToolDurationMs = 0
	}
	m.stopACPToolProgressTickerLocked(sessionID)
	settleACPContextUsageLocked(st)
	return snapshotACPSessionUsage(st)
}

// takeMaxTurnsHit 取出并清除本回合 max_turns 熔断标记。
func (m *Manager) takeMaxTurnsHit(sessionID string) bool {
	if m == nil {
		return false
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := m.turnStreams[sessionID]
	if ts == nil || !ts.MaxTurnsHit {
		return false
	}
	ts.MaxTurnsHit = false
	return true
}

const taskReportSkip = "skip"

// takeCompactContinueHit 取出满轮次压缩续跑标记。
func (m *Manager) takeCompactContinueHit(sessionID string) bool {
	if m == nil {
		return false
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := m.turnStreams[sessionID]
	if ts == nil || !ts.CompactContinueHit {
		return false
	}
	ts.CompactContinueHit = false
	return true
}

func (m *Manager) peekCompactContinueHit(sessionID string) bool {
	if m == nil {
		return false
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := m.turnStreams[sessionID]
	return ts != nil && ts.CompactContinueHit
}

func (m *Manager) armCompactContinue(sessionID string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.turnState(sessionID).CompactContinueArmed = true
}

func (m *Manager) takeCompactContinueArmed(sessionID string) bool {
	if m == nil {
		return false
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := m.turnStreams[sessionID]
	if ts == nil || !ts.CompactContinueArmed {
		return false
	}
	ts.CompactContinueArmed = false
	return true
}

func (m *Manager) setTaskReportKind(sessionID, kind string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.turnState(sessionID).TaskReportKind = strings.TrimSpace(kind)
}

func (m *Manager) takeTaskReportKind(sessionID string) string {
	if m == nil {
		return ""
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := m.turnStreams[sessionID]
	if ts == nil {
		return ""
	}
	kind := ts.TaskReportKind
	ts.TaskReportKind = ""
	return kind
}

// finalizeCursorACPPrompt 在 CallStream 返回后收口：已有 terminal 则只保证耗时已结算；否则补发终态带上用量。
func (m *Manager) finalizeCursorACPPrompt(sessionID, userID string, callErr error) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	m.sealOrphanACPTools(sessionID, userID)
	if m.hasPromptTurnTerminal(sessionID) {
		_ = m.commitACPPromptUsage(sessionID)
		m.speakMissingReplyIfNeeded(sessionID, userID)
		m.replayUnconsumedSteer(sessionID, userID)
		return
	}
	usage := m.commitACPPromptUsage(sessionID)
	status := "resolved"
	reason := ""
	if m.takeMaxTurnsHit(sessionID) {
		status = "failed"
		reason = "max_turns"
		m.setTaskReportKind(sessionID, kernel.TaskReportMaxTurns)
	} else if callErr != nil {
		if isUserPromptCancel(callErr) {
			status = "canceled"
			if m.takeAskEndedTurn(sessionID) {
				status = "resolved"
				m.setTaskReportKind(sessionID, taskReportSkip)
			} else if m.peekCompactContinueHit(sessionID) {
				status = "resolved"
				reason = "compact_continue"
			}
		} else {
			status = "failed"
			reason = callErr.Error()
		}
	}
	if status == "resolved" {
		m.speakMissingReplyIfNeeded(sessionID, userID)
	}
	m.replayUnconsumedSteer(sessionID, userID)
	data := map[string]any{"status": status}
	if reason != "" {
		data["reason"] = reason
	}
	if usage != nil {
		data["sessionUsage"] = usage
	}
	terminalData := m.normalizeTurnTerminal(sessionID, data)
	envelope := wsx.Envelope{
		ProtocolVersion: wsx.ProtocolVersion,
		EventID:         uuid.NewString(),
		SessionID:       sessionID,
		RunID:           "main",
		Seq:             m.nextSeq(sessionID),
		Timestamp:       time.Now().UTC(),
		OwnerUserID:     userID,
		Kind:            "terminal",
		Type:            "turn.terminal",
		Data:            terminalData,
	}
	m.projectWorkStatsUsage(sessionID, userID, terminalData)
	m.markPromptTurnTerminal(sessionID)
	_ = m.pushEnvelope(sessionID, envelope)
	meta := map[string]any{}
	if usage != nil {
		meta["sessionUsage"] = usage
	}
	if contextUsage := m.acpContextUsagePayload(sessionID); contextUsage != nil {
		meta["contextUsage"] = contextUsage
	}
	if len(meta) > 0 {
		_ = m.pushEnvelope(sessionID, wsx.NewSnapshot(sessionID, userID, "session.snapshot", meta))
	}
}

const missingReplyText = "这一轮工具跑完了，但我没有通过 Reply 把结论发给你。请再发一句，我接着算完并回复。"

// resetPromptReplyState 新一轮开口时清零 Reply 送达标记，并记下 beat（AgentLoop / Cursor 共用）。
func (m *Manager) resetPromptReplyState(sessionID, beat string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := m.turnState(sessionID)
	ts.PromptBeat = strings.TrimSpace(beat)
	ts.ChannelReplyOK = false
}

// speakMissingReplyIfNeeded 助手本尊、用户开口回合结束仍未 Reply 时，补一条可见说明，避免 IM 空白收口。
func (m *Manager) speakMissingReplyIfNeeded(sessionID, userID string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	userID = strings.TrimSpace(userID)
	if sessionID == "" || userID == "" {
		return
	}
	m.mu.Lock()
	ts := m.turnStreams[sessionID]
	ok, beat := false, ""
	if ts != nil {
		ok = ts.ChannelReplyOK
		beat = strings.TrimSpace(ts.PromptBeat)
	}
	m.mu.Unlock()
	if ok || beat != "" {
		return
	}
	if !m.sessionIsAssistant(userID, sessionID) {
		return
	}
	m.pushChannelReply(sessionID, userID, map[string]any{
		"kind": "text",
		"text": missingReplyText,
	})
}

func (m *Manager) sessionIsAssistant(userID, sessionID string) bool {
	if m == nil || m.store == nil {
		return false
	}
	_, err := m.store.GetBotBySession(context.Background(), userID, sessionID)
	return err == nil
}

// sessionIsLongTask 助手名下的长任务：挂了 bot_id，且不是本尊会话。
func (m *Manager) sessionIsLongTask(userID, sessionID string) bool {
	if m == nil || m.store == nil || m.sessionIsAssistant(userID, sessionID) {
		return false
	}
	botID, err := m.store.SessionBotID(context.Background(), userID, sessionID)
	return err == nil && strings.TrimSpace(botID) != ""
}

// sealOrphanACPTools 回合收口时给仍未 completed 的 ACP 工具补 cancelled 结果，UI 显示失败而非「已结束」。
func (m *Manager) sealOrphanACPTools(sessionID, userID string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	userID = strings.TrimSpace(userID)
	snaps := m.snapshotACPActiveTools(sessionID)
	if len(snaps) == 0 {
		return
	}
	for _, snap := range snaps {
		toolCallID := strings.TrimSpace(snap.toolCallID)
		if toolCallID == "" {
			continue
		}
		elapsedMs := m.finishACPTool(sessionID, toolCallID)
		raction, rindex := m.beginOrUpdateACPToolResult(sessionID, toolCallID)
		msg := acpToolResultMessage(toolCallID, "tool call ended without a result", true, elapsedMs)
		itemID := "tool-result:" + toolCallID
		data := map[string]any{
			"itemId": itemID, "index": rindex, "itemKind": "tool_result", "message": msg,
		}
		if raction == "message_added" {
			_ = m.pushEnvelope(sessionID, m.itemEmitBase(sessionID, userID, "", "main", "delta", TypeItemStarted, data))
		}
		_ = m.pushEnvelope(sessionID, m.itemEmitBase(sessionID, userID, "", "main", "delta", TypeItemCompleted, data))
		_ = m.pushEnvelope(sessionID, m.itemEmitBase(sessionID, userID, "", "main", "delta", TypeToolProgress, map[string]any{
			"toolUseId":          toolCallID,
			"toolName":           snap.toolName,
			"elapsedTimeSeconds": elapsedMs / 1000,
			"totalLines":         0,
			"outputTail":         "tool call ended without a result",
		}))
	}
}

// ensureACPUsageStateLocked 返回会话用量状态（调用方必须已持锁）。
func (m *Manager) ensureACPUsageStateLocked(sessionID string) *acpSessionUsageState {
	if m.acpSessionUsage == nil {
		m.acpSessionUsage = make(map[string]*acpSessionUsageState)
	}
	st := m.acpSessionUsage[sessionID]
	if st == nil {
		st = &acpSessionUsageState{}
		m.acpSessionUsage[sessionID] = st
	}
	return st
}

// snapshotACPSessionUsage 生成前端 / 落库所需的 sessionUsage 全字段快照。
func snapshotACPSessionUsage(st *acpSessionUsageState) map[string]any {
	if st == nil {
		return nil
	}
	total := st.inputTokens + st.outputTokens
	if total <= 0 && st.activeDurationMs <= 0 {
		return nil
	}
	return map[string]any{
		"totalTokens":         total,
		"inputTokens":         st.inputTokens,
		"outputTokens":        st.outputTokens,
		"cacheReadTokens":     0,
		"cacheCreationTokens": 0,
		"activeDurationMs":    st.activeDurationMs,
		"apiDurationMs":       st.apiDurationMs,
		"toolDurationMs":      st.toolDurationMs,
		"contextUsedTokens":   st.contextUsedTokens,
	}
}

// acpContextUsed 返回当前上下文占用（估算或 usage_update 实测）。
func (m *Manager) acpContextUsed(sessionID string) int {
	if m == nil {
		return 0
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.acpSessionUsage[sessionID]
	if st == nil {
		return 0
	}
	return st.contextUsedTokens
}

// resetACPContextUsage 压缩后占用归零，累计流入量保留，后续按增量涨。
func (m *Manager) resetACPContextUsage(sessionID string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.ensureACPUsageStateLocked(sessionID)
	st.settledTokens = st.inputTokens + st.outputTokens
	st.contextUsedTokens = 0
}

// acpContextUsagePayload 返回上下文占用：有 usage_update 时用实测，否则用增量估算；上限为本尊压缩门闩。
func (m *Manager) acpContextUsagePayload(sessionID string) map[string]any {
	if m == nil {
		return nil
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.acpSessionUsage[sessionID]
	if st == nil {
		return nil
	}
	return acpContextUsageFromState(st)
}

// acpContextUsageFromState 用当前占用与产品压缩上限生成 contextUsage。
func acpContextUsageFromState(st *acpSessionUsageState) map[string]any {
	if st == nil {
		return nil
	}
	used := st.contextUsedTokens
	if used <= 0 {
		return nil
	}
	window := kernel.BotCompactTokens
	if window <= 0 {
		return nil
	}
	percentage := math.Round((float64(used)/float64(window))*1000) / 10
	if percentage < 0 {
		percentage = 0
	}
	return map[string]any{
		"totalTokens":  used,
		"rawMaxTokens": window,
		"percentage":   percentage,
		// Cursor ACP 无细分类，整段占用记为 Conversation；用 []any 与 JSON 回放口径一致。
		"categories": acpConversationCategories(used),
	}
}

// applyACPUsageUpdate 消化标准 ACP usage_update（used/size）；Cursor 上报真实占用时覆盖估算值。
func (m *Manager) applyACPUsageUpdate(sessionID string, update map[string]any) map[string]any {
	if m == nil || update == nil {
		return nil
	}
	sessionID = NormalizeSessionID(sessionID)
	used := numberValue(update["used"], -1)
	size := numberValue(update["size"], -1)
	if sessionID == "" || used < 0 || size <= 0 {
		return nil
	}
	percentage := math.Round((float64(used)/float64(size))*1000) / 10
	if percentage < 0 {
		percentage = 0
	}
	m.mu.Lock()
	st := m.ensureACPUsageStateLocked(sessionID)
	st.contextUsedTokens = used
	m.mu.Unlock()
	return map[string]any{
		"totalTokens":  used,
		"rawMaxTokens": size,
		"percentage":   percentage,
		"categories":   acpConversationCategories(used),
	}
}

// acpConversationCategories 生成 Cursor ACP 的 Context 分项（单桶 Conversation）。
func acpConversationCategories(tokens int) []any {
	if tokens < 0 {
		tokens = 0
	}
	return []any{
		map[string]any{
			"name":   "Conversation",
			"tokens": tokens,
			"color":  "rgb(234,88,12)",
		},
	}
}

// estimateACPTokens 用 rune 数 / 4 估算 token（与仓内 classifierChars/4 一致）。
func estimateACPTokens(text string) int {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	n := utf8.RuneCountInString(text)
	return (n + 3) / 4
}

// estimateACPTokensAny 将任意 JSON 可序列化值估算为 token。
func estimateACPTokensAny(value any) int {
	if value == nil {
		return 0
	}
	switch typed := value.(type) {
	case string:
		return estimateACPTokens(typed)
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return 0
		}
		return estimateACPTokens(string(encoded))
	}
}
