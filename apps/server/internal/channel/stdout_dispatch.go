package channel

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"autoai/agent/internal/agentloop"
	"autoai/agent/internal/common/httpx"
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
