package channel

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"autoai/agent/internal/agentloop"
	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/common/httpx"
	"autoai/agent/internal/common/tooltitle"
	"autoai/agent/internal/common/wsx"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/runner"

	"github.com/google/uuid"
)

// pushEnvelope 将 v4 信封投递给 listen 命中该 session 的通道连接，并按类型落库。
// item.delta / turn.progress 等 liveOnly 只推不落；其余先落库再推。
func (m *Manager) pushEnvelope(sessionID string, envelope wsx.Envelope) error {
	started := time.Now()
	step := time.Now()
	m.trackTurnRuntime(sessionID, envelope)
	notePushSlow("track", time.Since(step), envelope)

	if envelope.ProtocolVersion == 0 {
		envelope.ProtocolVersion = wsx.ProtocolVersion
	}
	step = time.Now()
	m.projectContextUsageState(sessionID, envelope)
	notePushSlow("context_usage", time.Since(step), envelope)

	if !liveOnlyEnvelope(envelope.Type) {
		if err := m.persistSessionEnvelope(context.Background(), envelope); err != nil {
			notePushSlow("total", time.Since(started), envelope, "err", err.Error())
			return err
		}
	}
	step = time.Now()
	session, ok := m.sessionInfo(sessionID)
	if !ok {
		notePushSlow("total", time.Since(started), envelope, "lookup", "no_session")
		return nil
	}
	userID := strings.TrimSpace(session.UserID)
	if userID == "" {
		notePushSlow("total", time.Since(started), envelope, "lookup", "no_user")
		return nil
	}
	conns := m.sessionConnections(sessionID, userID)
	notePushSlow("lookup", time.Since(step), envelope, "conns", len(conns))
	err := m.pushToConnections(conns, envelope)
	notePushSlow("total", time.Since(started), envelope, "conns", len(conns))
	return err
}

// notePushSlow 只在单步超过 200ms 时记下，用来拆 item.completed 上的数秒等待。
func notePushSlow(step string, d time.Duration, envelope wsx.Envelope, extra ...any) {
	if d < 200*time.Millisecond {
		return
	}
	args := []any{
		"step", step,
		"ms", d.Milliseconds(),
		"type", envelope.Type,
		"sessionId", envelope.SessionID,
		"eventId", envelope.EventID,
	}
	args = append(args, extra...)
	slog.Warn("push envelope slow", args...)
}

// projectContextUsageState 把信封里的 contextUsage 投影到 sessions.context_usage（直播帧也写）。
// ACP Conversation 单桶只更新总量，保留已补全的 System/Tools 等分项。
func (m *Manager) projectContextUsageState(sessionID string, envelope wsx.Envelope) {
	if m == nil || m.store == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		sessionID = NormalizeSessionID(envelope.SessionID)
	}
	if sessionID == "" {
		return
	}
	data, ok := envelope.Data.(map[string]any)
	if !ok || data == nil {
		return
	}
	raw, ok := data["contextUsage"]
	if !ok {
		return
	}
	if raw == nil {
		_ = m.store.UpsertSessionContextUsage(context.Background(), sessionID, nil)
		return
	}
	usage, ok := raw.(map[string]any)
	if !ok || usage == nil {
		return
	}
	ctx := context.Background()
	if agentloop.ContextUsageConversationOnly(usage) {
		if existing, err := m.store.GetSessionContextUsage(ctx, sessionID); err == nil {
			if merged := rebaseContextUsageTotal(existing, usage); merged != nil {
				_ = m.store.UpsertSessionContextUsage(ctx, sessionID, merged)
				return
			}
		}
	}
	_ = m.store.UpsertSessionContextUsage(ctx, sessionID, usage)
}

// rebaseContextUsageTotal 用新总量刷新已有完整分项：非 Conversation 保持，差额写回 Conversation。
func rebaseContextUsageTotal(existing, incoming map[string]any) map[string]any {
	if existing == nil || incoming == nil {
		return nil
	}
	if agentloop.ContextUsageConversationOnly(existing) {
		return nil
	}
	total := intFromUsageMap(incoming["totalTokens"])
	if total <= 0 {
		total = intFromUsageMap(existing["totalTokens"])
	}
	rawMax := intFromUsageMap(incoming["rawMaxTokens"])
	if rawMax <= 0 {
		rawMax = intFromUsageMap(existing["rawMaxTokens"])
	}
	rawCats, _ := existing["categories"].([]any)
	if len(rawCats) == 0 {
		return nil
	}
	kept := make([]any, 0, len(rawCats))
	other := 0
	for _, item := range rawCats {
		cat, ok := item.(map[string]any)
		if !ok || cat == nil {
			continue
		}
		id := strings.ToLower(strings.TrimSpace(stringFromUsageMap(cat["id"])))
		name := strings.ToLower(strings.TrimSpace(stringFromUsageMap(cat["name"])))
		if id == "conversation" || name == "conversation" {
			continue
		}
		tokens := intFromUsageMap(cat["tokens"])
		if tokens <= 0 {
			continue
		}
		other += tokens
		kept = append(kept, cat)
	}
	if len(kept) == 0 {
		return nil
	}
	residual := total - other
	if residual < 0 {
		residual = 0
	}
	if residual > 0 {
		kept = append(kept, map[string]any{
			"id":     "conversation",
			"name":   "Conversation",
			"tokens": residual,
			"color":  "rgb(248,113,113)",
		})
	}
	percentage := 0.0
	if rawMax > 0 && total > 0 {
		percentage = float64(int(float64(total)/float64(rawMax)*1000+0.5)) / 10
	}
	return map[string]any{
		"totalTokens":  total,
		"rawMaxTokens": rawMax,
		"percentage":   percentage,
		"categories":   kept,
	}
}

func intFromUsageMap(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		return 0
	}
}

func stringFromUsageMap(v any) string {
	s, _ := v.(string)
	return s
}

// translateAndDeliver 是 Backend 事件的唯一翻译与投递入口（ACP / AgentLoop / permission）。
func (m *Manager) translateAndDeliver(
	sessionID, userID string,
	turnHook func(runner.Event) error,
	event runner.Event,
) error {
	wrappedOnEvent := turnHook
	if wrappedOnEvent != nil {
		if err := wrappedOnEvent(event); err != nil {
			return err
		}
	}

	switch event.Type {
	case "agentloop.event":
		return m.deliverAgentLoopEvent(sessionID, userID, event.Data)
	case "acp.update":
		for _, envelope := range m.translateACPUpdate(sessionID, userID, event.Data) {
			if envelope.Type == TypeItemStarted || envelope.Type == TypeItemDelta || envelope.Type == TypeItemCompleted {
				m.markPromptTurnDelta(sessionID)
			}
			if envelope.Type == "turn.terminal" {
				if data, ok := envelope.Data.(map[string]any); ok {
					envelope.Data = m.normalizeTurnTerminal(sessionID, data)
				}
				m.markPromptTurnTerminal(sessionID)
				m.clearPromptTurnDelta(sessionID)
			}
			if err := m.pushEnvelope(sessionID, envelope); err != nil {
				return err
			}
		}
	case "permission.request":
		// input 来自 runner 摊平的 _meta.autoai.input；缺失时空 map（Cursor 标准权限无此字段）。
		input := map[string]any{}
		if raw, ok := event.Data["input"].(map[string]any); ok && raw != nil {
			input = raw
		}
		toolName := stringValue(event.Data["title"], "tool")
		toolUseID := stringValue(event.Data["toolCallId"], "")
		data := map[string]any{
			"requestId":   event.Data["requestId"],
			"toolName":    toolName,
			"toolUseId":   toolUseID,
			"description": stringValue(event.Data["message"], ""),
			"input":       input,
		}
		if event.RequestID != "" {
			data["acpRequestId"] = event.RequestID
		}
		// CreatePlan：把计划正文回填到已有 tool_use，避免工具行只剩 _toolName。
		if toolName == "CreatePlan" && toolUseID != "" && len(input) > 0 {
			if path := toolMutateFilePath("CreatePlan", input); path != "" {
				m.noteSessionFilePath(sessionID, userID, path)
			}
			if index, ok := m.lookupACPToolUse(sessionID, toolUseID); ok {
				delta := wsx.Envelope{
					ProtocolVersion: wsx.ProtocolVersion,
					EventID:         uuid.NewString(),
					SessionID:       sessionID,
					TurnID:          "",
					RunID:           "main",
					Seq:             m.nextSeq(sessionID),
					Timestamp:       time.Now().UTC(),
					OwnerUserID:     userID,
					Kind:            "delta",
					Type:            TypeItemCompleted,
					Data: map[string]any{
						"itemId":   "tool-use:" + toolUseID,
						"index":    index,
						"itemKind": "tool_use",
						"message":  acpToolUseMessage(toolUseID, "Create Plan", input, time.Now().UTC().Format(time.RFC3339Nano)),
					},
				}
				if err := m.pushEnvelope(sessionID, delta); err != nil {
					return err
				}
			}
		}
		envelope := wsx.Envelope{
			ProtocolVersion: wsx.ProtocolVersion,
			EventID:         uuid.NewString(),
			SessionID:       sessionID,
			TurnID:          "",
			RunID:           "main",
			Seq:             m.nextSeq(sessionID),
			Timestamp:       time.Now().UTC(),
			OwnerUserID:     userID,
			Kind:            "terminal",
			Type:            "permission.request",
			Data:            data,
		}
		if err := m.pushEnvelope(sessionID, envelope); err != nil {
			return err
		}
	case "question.request":
		go m.answerQuestionViaPlugin(sessionID, event.Data)
	case "runner.error":
		envelope := wsx.NewSnapshot(sessionID, userID, "session.error", httpx.ErrorPayload(event.Error))
		if err := m.pushEnvelope(sessionID, envelope); err != nil {
			return err
		}
	case "acp.response":
		// 仅 Cursor ACP：无 _meta.autoai.turn.terminal 时，用 stopReason 合成终态。
		// 本仓 TS 路径由 session/update 携带完整 turn.terminal，此处不得重复合成。
		if be := m.backendForSession(sessionID); be != nil && be.Protocol() == backendProtocolCursor {
			if !m.hasPromptTurnTerminal(sessionID) {
				if stopReason, ok := event.Data["stopReason"].(string); ok && strings.TrimSpace(stopReason) != "" {
					maxTurns := m.takeMaxTurnsHit(sessionID)
					if maxTurns {
						m.setTaskReportKind(sessionID, kernel.TaskReportMaxTurns)
					}
					status, reason := acpTerminalFromStop(stopReason, m.peekPromptAssistantText(sessionID), maxTurns)
					if status == "canceled" {
						if m.takeAskEndedTurn(sessionID) {
							status = "resolved"
							m.setTaskReportKind(sessionID, taskReportSkip)
						} else if m.peekCompactContinueHit(sessionID) {
							status = "resolved"
							reason = "compact_continue"
						}
					}
					terminalData := map[string]any{
						"status":     status,
						"stopReason": stopReason,
					}
					if reason != "" {
						terminalData["reason"] = reason
					}
					if sessionUsage := m.commitACPPromptUsage(sessionID); sessionUsage != nil {
						terminalData["sessionUsage"] = sessionUsage
					}
					// 收口前把 Coalescer 未推正文推出去。
					heldBase := func(kind string, eventType string, data any, artifacts any) wsx.Envelope {
						env := wsx.Envelope{
							ProtocolVersion: wsx.ProtocolVersion,
							EventID:         uuid.NewString(),
							SessionID:       sessionID,
							RunID:           "main",
							Seq:             m.nextSeq(sessionID),
							Timestamp:       time.Now().UTC(),
							OwnerUserID:     userID,
							Kind:            kind,
							Type:            eventType,
							Data:            data,
						}
						if artifacts != nil {
							env.Artifacts = artifacts
						}
						return env
					}
					for _, held := range m.takeACPAssistantHeldEnvelope(sessionID, userID, heldBase) {
						if held.Type == TypeItemCompleted || held.Type == TypeItemStarted {
							m.markPromptTurnDelta(sessionID)
						}
						if err := m.pushEnvelope(sessionID, held); err != nil {
							return err
						}
					}
					normalizedTerminal := m.normalizeTurnTerminal(sessionID, terminalData)
					envelope := wsx.Envelope{
						ProtocolVersion: wsx.ProtocolVersion,
						EventID:         uuid.NewString(),
						SessionID:       sessionID,
						TurnID:          "",
						RunID:           "main",
						Seq:             m.nextSeq(sessionID),
						Timestamp:       time.Now().UTC(),
						OwnerUserID:     userID,
						Kind:            "terminal",
						Type:            "turn.terminal",
						Data:            normalizedTerminal,
					}
					m.projectWorkStatsUsage(sessionID, userID, normalizedTerminal)
					m.markPromptTurnTerminal(sessionID)
					if err := m.pushEnvelope(sessionID, envelope); err != nil {
						return err
					}
					meta := map[string]any{}
					if sessionUsage, ok := terminalData["sessionUsage"]; ok {
						meta["sessionUsage"] = sessionUsage
					}
					if contextUsage := m.acpContextUsagePayload(sessionID); contextUsage != nil {
						meta["contextUsage"] = contextUsage
					}
					if len(meta) > 0 {
						if err := m.pushEnvelope(sessionID, wsx.NewSnapshot(sessionID, userID, "session.snapshot", meta)); err != nil {
							return err
						}
					}
				}
			}
		}
		m.resetPromptTurnStream(sessionID)
	case "cursor.extension":
		method, _ := event.Data["method"].(string)
		params, _ := event.Data["params"].(map[string]any)
		if params == nil {
			params = map[string]any{}
		}
		envelope := wsx.Envelope{
			ProtocolVersion: wsx.ProtocolVersion,
			EventID:         uuid.NewString(),
			SessionID:       sessionID,
			TurnID:          "",
			RunID:           "main",
			Seq:             m.nextSeq(sessionID),
			Timestamp:       time.Now().UTC(),
			OwnerUserID:     userID,
			Kind:            "delta",
			Type:            "cursor.extension",
			Data: map[string]any{
				"method": method,
				"params": params,
				"id":     event.Data["id"],
			},
		}
		if method == "cursor/task" {
			envelope.Type = "run.lifecycle"
			envelope.Kind = "delta"
			envelope.Data = map[string]any{
				"phase":  "started",
				"source": "cursor/task",
				"method": method,
				"params": params,
				"taskId": stringValue(params["agentId"], stringValue(params["id"], "")),
				"title":  stringValue(params["description"], stringValue(params["prompt"], "cursor task")),
			}
		}
		if err := m.pushEnvelope(sessionID, envelope); err != nil {
			return err
		}
	default:
		envelope := wsx.NewRunnerEvent(sessionID, userID, event.Type, event.Data)
		if err := m.pushEnvelope(sessionID, envelope); err != nil {
			return err
		}
	}
	return nil
}

// deliverAgentLoopEvent 把 AgentLoop 事件翻成 v3 envelope（或权限）后投递。
func (m *Manager) deliverAgentLoopEvent(sessionID, userID string, raw map[string]any) error {
	if raw == nil {
		return nil
	}
	evType := stringValue(raw["type"], "")
	kind := stringValue(raw["kind"], "delta")
	if kind == "" {
		kind = "delta"
	}
	turnID := stringValue(raw["turnId"], "")
	runID := stringValue(raw["runId"], "main")
	if runID == "" {
		runID = "main"
	}
	data, _ := raw["data"].(map[string]any)
	env := wsx.Envelope{
		ProtocolVersion: wsx.ProtocolVersion,
		EventID:         uuid.NewString(),
		SessionID:       sessionID,
		TurnID:          turnID,
		RunID:           runID,
		Seq:             m.nextSeq(sessionID),
		Timestamp:       time.Now().UTC(),
		OwnerUserID:     userID,
		AgentName:       userID,
		Kind:            kind,
		Type:            evType,
		Data:            data,
	}
	switch evType {
	case TypeItemStarted, TypeItemDelta, TypeItemCompleted:
		m.markPromptTurnDelta(sessionID)
		m.noteAgentLoopFileChange(sessionID, userID, data)
	case "turn.terminal":
		if data != nil {
			env.Data = m.normalizeTurnTerminal(sessionID, data)
			m.projectWorkStatsUsage(sessionID, userID, data)
			if status, _ := data["status"].(string); strings.EqualFold(strings.TrimSpace(status), "resolved") {
				m.speakMissingReplyIfNeeded(sessionID, userID)
			}
		}
		if runID == "" || runID == "main" {
			m.markPromptTurnTerminal(sessionID)
			m.clearPromptTurnDelta(sessionID)
		}
	case agentloop.ContextCheckpointEvent:
		return m.persistSessionEnvelope(context.Background(), env)
	case "permission.request":
		return m.translateAndDeliver(sessionID, userID, nil, runner.Event{
			Type: "permission.request",
			Data: loopPermissionData(data),
		})
	}
	return m.pushEnvelope(sessionID, env)
}

// replayPendingPermissions 浏览器附着时把暖后端上仍挂起的 CreatePlan/Ask
// 重放为 permission.request，恢复 Build/表单。
func (m *Manager) replayPendingPermissions(sessionID, userID string) {
	be := m.backendForSession(sessionID)
	if be == nil || !be.Alive() {
		return
	}
	be.ReplayPermissions(func(event runner.Event) error {
		return m.translateAndDeliver(sessionID, userID, nil, event)
	})
}

func (m *Manager) resetPromptTurnStream(sessionID string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	// TerminalEmitted 保留到下一轮 beginACPPrompt，供 CallStream 返回后判断是否已合成终态。
	// ChannelReplyOK / PromptBeat 也保留到 finalize 的 speakMissingReply：acp.response 先 reset
	// 再收口时，若此处清掉会把已 Reply 的回合误判成空白收口。
	// 助手正文在 promptAssistantText，不跟 turnStreams 一起清。
	prevTerm, replyOK, beat := false, false, ""
	if st := m.turnStreams[sessionID]; st != nil {
		prevTerm = st.TerminalEmitted
		replyOK = st.ChannelReplyOK
		beat = st.PromptBeat
	}
	st := &turnStreamState{
		TerminalEmitted: prevTerm,
		ChannelReplyOK:  replyOK,
		PromptBeat:      beat,
	}
	if m.turnStreams == nil {
		m.turnStreams = map[string]*turnStreamState{}
	}
	m.turnStreams[sessionID] = st
	// acpNextIndex 跨 turn 保留，保证下一轮 message_added 使用新下标。
	m.mu.Unlock()
}

func acpTranscriptMessage(role, text string) map[string]any {
	return map[string]any{
		"type": role,
		"message": map[string]any{
			"role":    role,
			"content": []any{map[string]any{"type": "text", "text": text}},
		},
	}
}

func acpUserPromptMessage(text string) map[string]any {
	return acpTranscriptMessage("user", text)
}

// seedACPNextIndex 抬高 ACP 展示下标下限；只升不降，保证跨 turn / 重启后不回写旧槽。
func (m *Manager) seedACPNextIndex(sessionID string, nextIndex int) {
	if m == nil || nextIndex <= 0 {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.acpNextIndex == nil {
		m.acpNextIndex = make(map[string]int)
	}
	if m.acpNextIndex[sessionID] < nextIndex {
		m.acpNextIndex[sessionID] = nextIndex
	}
}

// snapshotDisplayNextIndex 展示时间线续写下标：优先 Snapshot.NextIndex（含缺口槽位），否则消息条数。
func snapshotDisplayNextIndex(snap runner.RuntimeConfigSnapshot) int {
	if snap.NextIndex > 0 {
		return snap.NextIndex
	}
	return len(snap.Messages)
}

// seedACPTranscriptFromSnapshot 按快照续写 ACP 展示下标。
// 冷启（内存下标为 0）时再与库内最大 item.completed+1 取高，避免 agentloop↔cursor 切换撞上旧槽、把墙钟冻在过去。
func (m *Manager) seedACPTranscriptFromSnapshot(ctx context.Context, sessionID string, snap runner.RuntimeConfigSnapshot) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	next := snapshotDisplayNextIndex(snap)
	m.mu.RLock()
	cur := 0
	if m.acpNextIndex != nil {
		cur = m.acpNextIndex[sessionID]
	}
	m.mu.RUnlock()
	if cur == 0 && m.store != nil {
		if max, err := m.store.MaxMainSessionDeltaIndex(ctx, sessionID); err == nil && max+1 > next {
			next = max + 1
		}
	}
	m.seedACPNextIndex(sessionID, next)
}

// pushACPUserPromptMessage 在 Cursor ACP prompt 开始时写入 user message_added，与助手共用 acpNextIndex。
// beat 非空时是开工、醒来或恢复：delta 带 scheduledTrigger，时间线按这个标题画一行。
func (m *Manager) pushACPUserPromptMessage(sessionID, userID, text, beat string) error {
	if m == nil {
		return nil
	}
	sessionID = NormalizeSessionID(sessionID)
	text = strings.TrimSpace(text)
	beat = strings.TrimSpace(beat)
	if sessionID == "" || (text == "" && beat == "") {
		return nil
	}
	m.mu.Lock()
	m.turnState(sessionID).PromptBeat = beat
	m.mu.Unlock()
	_, index := m.beginACPUserMessage(sessionID)
	m.addACPUsageText(sessionID, text, false)
	itemID := uuid.NewString()
	msg := acpUserPromptMessage(text)
	data := map[string]any{
		"itemId": itemID, "index": index, "itemKind": "user", "message": msg,
	}
	if beat != "" {
		data["scheduledTrigger"] = true
		data["beat"] = beat
	}
	if err := m.pushEnvelope(sessionID, m.itemEmitBase(sessionID, userID, "", "main", "delta", TypeItemStarted, data)); err != nil {
		m.rollbackACPUserMessage(sessionID, index)
		return err
	}
	if err := m.pushEnvelope(sessionID, m.itemEmitBase(sessionID, userID, "", "main", "delta", TypeItemCompleted, data)); err != nil {
		m.rollbackACPUserMessage(sessionID, index)
		return err
	}
	return nil
}

// rollbackACPUserMessage 撤销未落库成功的 user 槽位分配。
func (m *Manager) rollbackACPUserMessage(sessionID string, index int) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.acpNextIndex != nil && m.acpNextIndex[sessionID] == index+1 {
		m.acpNextIndex[sessionID] = index
	}
	if st := m.turnStreams[sessionID]; st != nil {
		st.UserEmitted = false
	}
}

func (m *Manager) hasACPUserEmitted(sessionID string) bool {
	if m == nil {
		return false
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.turnStreams[sessionID]
	return st != nil && st.UserEmitted
}

// beginACPUserMessage 分配 user 槽位并标记本 turn 已发射。
func (m *Manager) beginACPUserMessage(sessionID string) (action string, index int) {
	if m == nil {
		return "message_added", 0
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.acpNextIndex == nil {
		m.acpNextIndex = make(map[string]int)
	}
	st := m.turnState(sessionID)
	index = m.acpNextIndex[sessionID]
	m.acpNextIndex[sessionID] = index + 1
	st.UserEmitted = true
	return "message_added", index
}

func (m *Manager) appendACPAssistantChunkLocked(sessionID, chunk string) string {
	st := m.turnState(sessionID)
	st.AssistantBuf += chunk
	m.rememberPromptAssistantTextLocked(sessionID, st.AssistantBuf)
	return st.AssistantBuf
}

// beginOrUpdateACPAssistant 首片开槽，后续同 turn 累加；返回 first、index、itemId、累积全文。
func (m *Manager) beginOrUpdateACPAssistant(sessionID, chunk string) (first bool, index int, itemID, full string) {
	if m == nil {
		return true, 0, uuid.NewString(), chunk
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	full = m.appendACPAssistantChunkLocked(sessionID, chunk)
	st := m.turnState(sessionID)
	if m.acpNextIndex == nil {
		m.acpNextIndex = make(map[string]int)
	}
	if !st.AssistantStarted {
		index = m.acpNextIndex[sessionID]
		st.AssistantSlot = index
		st.AssistantItemID = uuid.NewString()
		m.acpNextIndex[sessionID] = index + 1
		st.AssistantStarted = true
		return true, index, st.AssistantItemID, full
	}
	return false, st.AssistantSlot, m.acpAssistantItemIDLocked(sessionID), full
}

// takeACPAssistantHeldEnvelope 工具/思考/终态前把未提交正文收口为 item.completed。
func (m *Manager) takeACPAssistantHeldEnvelope(
	sessionID, userID string,
	base func(kind string, eventType string, data any, artifacts any) wsx.Envelope,
) []wsx.Envelope {
	if m == nil {
		return nil
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	st := m.turnStreams[sessionID]
	if st == nil || !st.AssistantStarted || st.AssistantBuf == "" {
		m.mu.Unlock()
		return nil
	}
	if st.TextCoalescer != nil {
		_ = st.TextCoalescer.TakePending()
	}
	full := st.AssistantBuf
	index := st.AssistantSlot
	itemID := st.AssistantItemID
	if itemID == "" {
		itemID = uuid.NewString()
		st.AssistantItemID = itemID
	}
	m.mu.Unlock()
	_ = userID
	return []wsx.Envelope{base("delta", TypeItemCompleted, map[string]any{
		"itemId":   itemID,
		"index":    index,
		"itemKind": "assistant",
		"message":  acpTranscriptMessage("assistant", full),
	}, nil)}
}

// closeACPAssistantText 结束当前助手文本气泡，使后续 chunk / tool 占用新下标。
func (m *Manager) closeACPAssistantText(sessionID string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if st := m.turnStreams[sessionID]; st != nil {
		st.AssistantBuf = ""
		st.AssistantStarted = false
		st.AssistantSlot = 0
		st.AssistantItemID = ""
		st.TextCoalescer = nil
	}
}

func (m *Manager) allocACPIndexLocked(sessionID string) int {
	if m.acpNextIndex == nil {
		m.acpNextIndex = make(map[string]int)
	}
	index := m.acpNextIndex[sessionID]
	m.acpNextIndex[sessionID] = index + 1
	return index
}

func (m *Manager) beginOrUpdateACPToolUse(sessionID, toolCallID string) (action string, index int) {
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.turnState(sessionID)
	if st.ToolUseSlot == nil {
		st.ToolUseSlot = make(map[string]int)
	}
	if existing, ok := st.ToolUseSlot[toolCallID]; ok {
		return "message_updated", existing
	}
	index = m.allocACPIndexLocked(sessionID)
	st.ToolUseSlot[toolCallID] = index
	return "message_added", index
}

func (m *Manager) beginOrUpdateACPToolResult(sessionID, toolCallID string) (action string, index int) {
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.turnState(sessionID)
	if st.ToolResultSlot == nil {
		st.ToolResultSlot = make(map[string]int)
	}
	if existing, ok := st.ToolResultSlot[toolCallID]; ok {
		return "message_updated", existing
	}
	index = m.allocACPIndexLocked(sessionID)
	st.ToolResultSlot[toolCallID] = index
	return "message_added", index
}

func (m *Manager) lookupACPToolUse(sessionID, toolCallID string) (int, bool) {
	if m == nil {
		return 0, false
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.turnStreams[sessionID]
	if st == nil || st.ToolUseSlot == nil {
		return 0, false
	}
	index, ok := st.ToolUseSlot[toolCallID]
	return index, ok
}

func acpToolUseMessage(toolCallID, name string, input any, startedAt string) map[string]any {
	if input == nil {
		input = map[string]any{}
	}
	block := map[string]any{
		"type":  "tool_use",
		"id":    toolCallID,
		"name":  name,
		"input": input,
	}
	if title := tooltitle.FromInput(input); title != "" {
		block["title"] = title
	}
	if startedAt != "" {
		block["startedAt"] = startedAt
	}
	return map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"role":    "assistant",
			"content": []any{block},
		},
	}
}

func acpToolResultMessage(toolCallID, content string, isError bool, durationMs int) map[string]any {
	block := map[string]any{
		"type":        "tool_result",
		"tool_use_id": toolCallID,
		"content":     content,
		"durationMs":  durationMs,
	}
	if isError {
		block["is_error"] = true
	}
	return map[string]any{
		"type": "user",
		"message": map[string]any{
			"role":    "user",
			"content": []any{block},
		},
	}
}

// acpKindToToolName 将 ACP tool kind 映射为前端已注册的工具名。
// title 是人类可读摘要（Shell 时常为整段 command），不能当 name，否则顶栏会与入参摘要重复。
func acpKindToToolName(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "execute":
		return "Bash"
	case "read":
		return "Read"
	case "edit":
		return "Edit"
	case "write":
		// Cursor 写入常用 kind=write；与 edit 一样落到文件变更类。
		return "Write"
	case "delete":
		return "Delete"
	case "move":
		return "Move"
	case "search":
		return "Grep"
	case "fetch":
		return "Fetch"
	case "think":
		return "Think"
	default:
		return ""
	}
}

// acpUpdateToolName 读 ACP update.name（如 writeToolCall / read_file）并归一成前端工具短名。
func acpUpdateToolName(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "write", "writetoolcall", "write_file":
		return "Write"
	case "edit", "edittoolcall", "strreplace", "search_replace", "applypatch", "apply_patch":
		return "Edit"
	case "delete", "deletetoolcall", "delete_file":
		return "Delete"
	case "read", "readtoolcall", "read_file":
		return "Read"
	case "execute", "bash", "shell":
		return "Bash"
	default:
		return ""
	}
}

// acpPreferToolName 后续 update 常缺 kind/title，算出 "tool" 时保留已归一的短名（避免 Edit→tool）。
func acpPreferToolName(prev, next string) string {
	prev = strings.TrimSpace(prev)
	next = strings.TrimSpace(next)
	if next == "" {
		return prev
	}
	if strings.EqualFold(next, "tool") && prev != "" && !strings.EqualFold(prev, "tool") {
		return prev
	}
	return next
}

// acpToolDisplayName 解析工具展示名：优先 MCP rawInput；其次 ACP kind / update.name；最后才用短 title。
func acpToolDisplayName(update map[string]any) string {
	raw, _ := update["rawInput"].(map[string]any)
	if raw != nil {
		toolName := strings.TrimSpace(stringValue(raw["toolName"], ""))
		if toolName != "" {
			provider := strings.TrimSpace(stringValue(raw["providerIdentifier"], ""))
			if provider != "" {
				return "mcp__" + provider + "__" + toolName
			}
			// Cursor 本机工具：rawInput.toolName 也走归一（writeToolCall → Write）。
			if name := acpUpdateToolName(toolName); name != "" {
				return name
			}
			return toolName
		}
	}
	if name := acpKindToToolName(stringValue(update["kind"], "")); name != "" {
		return name
	}
	if name := acpUpdateToolName(stringValue(update["name"], "")); name != "" {
		return name
	}
	title := strings.TrimSpace(stringValue(update["title"], "tool"))
	// Cursor 常把「Write /abs/path」整段放进 title；先取首词归一，再决定是否当摘要丢掉。
	if fields := strings.Fields(title); len(fields) > 0 {
		if name := acpUpdateToolName(fields[0]); name != "" {
			return name
		}
	}
	// 含空白或过长的 title 多半是命令/摘要，不是工具短名。
	if title == "" || len(title) > 32 || strings.ContainsAny(title, " \t\n") {
		return "tool"
	}
	if name := acpUpdateToolName(title); name != "" {
		return name
	}
	return title
}

// acpToolInput 从 ACP tool_call 组装 tool_use.input（rawInput/input + locations/content.path）。
func acpToolInput(update map[string]any) any {
	input := map[string]any{}
	switch raw := update["rawInput"].(type) {
	case map[string]any:
		for key, value := range raw {
			input[key] = value
		}
	case nil:
		if other, ok := update["input"].(map[string]any); ok && other != nil {
			for key, value := range other {
				input[key] = value
			}
		} else if other, ok := update["input"]; ok && other != nil {
			return other
		}
	default:
		if raw != nil {
			return raw
		}
	}
	// Cursor MCP rawInput 常为 {args, providerIdentifier, toolName}；落库写成扁平 args，与 agentloop 一致。
	input = tools.FlattenMCPEnvelope(input)
	if _, hasPath := input["path"]; !hasPath {
		if _, hasFilePath := input["file_path"]; !hasFilePath {
			if path := strings.TrimSpace(stringValue(input["target_file"], "")); path != "" {
				// Cursor 部分写入工具用 target_file，归一成 path 供前端收集。
				input["path"] = path
			} else if path := acpLocationsPath(update["locations"]); path != "" {
				input["path"] = path
			} else if path := acpContentPath(update["content"]); path != "" {
				// Cursor Edit：常省略 rawInput/locations，只在 content.diff 带 path。
				input["path"] = path
			}
		}
	}
	// 把 content.diff 的 oldText/newText 写入 input，变更页才能还原增删正文。
	if diffPath, oldText, newText := acpContentDiffTexts(update["content"]); diffPath != "" || oldText != "" || newText != "" {
		if _, hasPath := input["path"]; !hasPath {
			if _, hasFilePath := input["file_path"]; !hasFilePath && diffPath != "" {
				input["path"] = diffPath
			}
		}
		if _, ok := input["oldText"]; !ok && oldText != "" {
			input["oldText"] = oldText
		}
		if _, ok := input["newText"]; !ok && newText != "" {
			input["newText"] = newText
		}
	}
	// execute：首包常只有 title（命令摘要），尚无 rawInput.command；先用 title 填上避免空标题。
	if strings.EqualFold(strings.TrimSpace(stringValue(update["kind"], "")), "execute") {
		if cmd := strings.TrimSpace(stringValue(input["command"], "")); cmd == "" {
			if title := strings.TrimSpace(stringValue(update["title"], "")); title != "" {
				input["command"] = title
			}
		}
	}
	return input
}

// acpLocationsPath 取 ACP locations 首个有效 path，补齐 Read/Edit 等缺 rawInput.path 的调用。
func acpLocationsPath(value any) string {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			loc, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if path := stringValue(loc["path"], ""); path != "" {
				return path
			}
		}
	case map[string]any:
		return stringValue(typed["path"], "")
	}
	return ""
}

// acpContentDiffTexts 从 ACP content.diff 取出 path / oldText / newText（多块时拼接）。
func acpContentDiffTexts(value any) (path, oldText, newText string) {
	switch typed := value.(type) {
	case []any:
		var oldParts, newParts []string
		for _, item := range typed {
			p, o, n := acpContentDiffTexts(item)
			if path == "" && p != "" {
				path = p
			}
			if o != "" {
				oldParts = append(oldParts, o)
			}
			if n != "" {
				newParts = append(newParts, n)
			}
		}
		return path, strings.Join(oldParts, "\n"), strings.Join(newParts, "\n")
	case map[string]any:
		switch stringValue(typed["type"], "") {
		case "diff":
			return stringValue(typed["path"], ""), stringValue(typed["oldText"], ""), stringValue(typed["newText"], "")
		case "content":
			return acpContentDiffTexts(typed["content"])
		}
	}
	return "", "", ""
}

// acpContentPath 从 ACP tool_call content（优先 diff.path）提取文件路径。
func acpContentPath(value any) string {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if path := acpContentBlockPath(item); path != "" {
				return path
			}
		}
	default:
		return acpContentBlockPath(value)
	}
	return ""
}

func acpContentBlockPath(value any) string {
	block, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	switch stringValue(block["type"], "") {
	case "diff":
		return stringValue(block["path"], "")
	case "content":
		// 嵌套 content 块本身无 path；若外层误带 path 仍可读。
		if path := stringValue(block["path"], ""); path != "" {
			return path
		}
		return acpContentBlockPath(block["content"])
	default:
		return stringValue(block["path"], "")
	}
}

// acpToolResultText 组装工具结果正文：先展平 content 块，再读 Cursor 的 rawOutput。
func acpToolResultText(update map[string]any) string {
	if text := contentBlocksText(update["content"]); text != "" {
		return text
	}
	return acpRawOutputText(update["rawOutput"])
}

// acpRawOutputText 将 Cursor ACP rawOutput（stdout/stderr/content/结构化对象）转为可读文本。
func acpRawOutputText(raw any) string {
	switch typed := raw.(type) {
	case nil:
		return ""
	case string:
		return typed
	case map[string]any:
		parts := make([]string, 0, 2)
		if stdout, ok := typed["stdout"].(string); ok && stdout != "" {
			parts = append(parts, stdout)
		}
		if stderr, ok := typed["stderr"].(string); ok && stderr != "" {
			parts = append(parts, stderr)
		}
		if len(parts) > 0 {
			return strings.Join(parts, "")
		}
		if content, ok := typed["content"]; ok && content != nil {
			switch c := content.(type) {
			case string:
				if c != "" {
					return c
				}
			default:
				if encoded, err := json.MarshalIndent(c, "", "  "); err == nil {
					return string(encoded)
				}
			}
		}
		if errMsg := stringValue(typed["error"], ""); errMsg != "" {
			return errMsg
		}
		encoded, err := json.MarshalIndent(typed, "", "  ")
		if err != nil {
			return ""
		}
		text := string(encoded)
		if text == "{}" || text == "null" {
			return ""
		}
		return text
	default:
		encoded, err := json.MarshalIndent(typed, "", "  ")
		if err != nil {
			return ""
		}
		return string(encoded)
	}
}

// acpDiffBlockText 将 ACP diff 块格式化为可展示文本。
func acpDiffBlockText(block map[string]any) string {
	path := stringValue(block["path"], "")
	oldText, _ := block["oldText"].(string)
	newText, _ := block["newText"].(string)
	var b strings.Builder
	if path != "" {
		b.WriteString("--- ")
		b.WriteString(path)
		b.WriteByte('\n')
		b.WriteString("+++ ")
		b.WriteString(path)
		b.WriteByte('\n')
	}
	if oldText != "" {
		b.WriteString(oldText)
		if !strings.HasSuffix(oldText, "\n") {
			b.WriteByte('\n')
		}
	}
	if newText != "" {
		b.WriteString(newText)
	}
	return b.String()
}

func (m *Manager) appendACPThoughtChunk(sessionID, chunk string) string {
	if m == nil {
		return chunk
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.turnState(sessionID)
	st.ThoughtBuf += chunk
	return st.ThoughtBuf
}

func (m *Manager) clearPromptTurnDelta(sessionID string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	if st := m.turnStreams[sessionID]; st != nil {
		st.HadConversationDelta = false
	}
	m.mu.Unlock()
}

func (m *Manager) markPromptTurnDelta(sessionID string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	m.turnState(sessionID).HadConversationDelta = true
	m.mu.Unlock()
}

func (m *Manager) markPromptTurnTerminal(sessionID string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.Lock()
	m.turnState(sessionID).TerminalEmitted = true
	m.mu.Unlock()
}

func (m *Manager) hasPromptTurnTerminal(sessionID string) bool {
	if m == nil {
		return false
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.turnStreams[sessionID]
	return st != nil && st.TerminalEmitted
}

// normalizeTurnTerminal 防止「无 conversation.delta 的空 resolved」被 UI 当成已成功完成。
// 本轮已出字、已调工具或助手缓冲非空时保留 resolved（Coalescer 收口帧可能尚未 mark delta）。
func (m *Manager) normalizeTurnTerminal(sessionID string, data map[string]any) map[string]any {
	if data == nil {
		data = map[string]any{}
	}
	status := stringValue(data["status"], "")
	resultText := stringValue(data["resultText"], "")
	sessionID = NormalizeSessionID(sessionID)
	m.mu.RLock()
	st := m.turnStreams[sessionID]
	sawWork := false
	if st != nil {
		sawWork = st.HadConversationDelta || st.AssistantStarted || len(st.ToolUseSlot) > 0 || len(st.ToolResultSlot) > 0
	}
	m.mu.RUnlock()
	if status == "resolved" && resultText == "" && !sawWork {
		out := map[string]any{
			"status": "failed",
			"reason": "empty_output",
		}
		for _, key := range []string{"sessionUsage", "scheduledTrigger"} {
			if value, ok := data[key]; ok {
				out[key] = value
			}
		}
		return out
	}
	return data
}
