package channel

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"time"

	"autoai/agent/internal/agentloop"
	"autoai/agent/internal/agentloop/llm"
	agentlooptools "autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/botruntime"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/runner"
)

const backendProtocolBotFast = "botfast"

// botFastBackend 快速模式本尊：Realtime 文本追加，不跑 agentloop。
type botFastBackend struct {
	m         *Manager
	sessionID string
	userID    string
	botID     string
	driver    botruntime.AppendDriver
	kind      string
}

func (b *botFastBackend) Protocol() string { return backendProtocolBotFast }

func (b *botFastBackend) Alive() bool {
	return b != nil && b.driver != nil
}

func (b *botFastBackend) AbortHard() {}

func (b *botFastBackend) Close(reason string) {
	if b == nil || b.m == nil {
		return
	}
	if taken := b.m.takeBackend(b.sessionID); taken != nil {
		taken.release(reason)
	}
}

func (b *botFastBackend) release(reason string) {
	if b == nil {
		return
	}
	if b.driver != nil {
		b.driver.Close()
		b.driver = nil
	}
	if reason != "" {
		slog.Info("closeBotFast", "sessionId", b.sessionID, "reason", reason)
	}
}

func (b *botFastBackend) NotifyCancel() {}

func (b *botFastBackend) ReplayPermissions(func(runner.Event) error) {}

func (b *botFastBackend) RespondPermission(map[string]any) error {
	return errBackendNotReady
}

func (b *botFastBackend) EndTurnAwaitingUser() bool {
	return true
}

func (b *botFastBackend) HostToolContext(func(agentlooptools.PluginCallEvent)) (*agentlooptools.Context, bool) {
	return nil, false
}

func (b *botFastBackend) SetSessionMode(context.Context, string) error { return nil }

func (b *botFastBackend) Steer(text string) error {
	_ = text
	return agentloop.ErrSteerInactive
}

func (m *Manager) ensureBotFastBackend(ctx context.Context, sessionID, userID string, bot store.Bot, snapshot runner.RuntimeConfigSnapshot) (sessionBackend, error) {
	sessionID = NormalizeSessionID(sessionID)
	if m.liveRunning(sessionID) {
		return nil, errors.New("活会话正在操作这块桌面")
	}
	if be := m.backendForSession(sessionID); be != nil {
		if bf, ok := be.(*botFastBackend); ok && bf.Alive() {
			return bf, nil
		}
		be.Close("switch_botfast")
	}
	model := snapshot.Spec.Model
	cfg := llm.Config{
		Protocol:  strings.TrimSpace(model.Protocol),
		BaseURL:   strings.TrimSpace(model.BaseURL),
		APIKey:    strings.TrimSpace(model.APIKey),
		AuthToken: strings.TrimSpace(model.AuthToken),
		Model:     strings.TrimSpace(model.Name),
	}
	if cfg.Protocol == "" {
		cfg.Protocol = "openai"
	}
	kind := botruntime.ResolveAppendKind(cfg.Protocol, cfg.BaseURL)
	if kind == botruntime.AppendNone {
		_ = m.upsertSessionEnv(ctx, userID, sessionID, botruntime.ClearHandlePatch())
		return nil, botruntime.ErrAppendUnsupported
	}
	driver, err := botruntime.NewAppendDriver(kind, cfg)
	if err != nil {
		return nil, err
	}
	bf := &botFastBackend{
		m:         m,
		sessionID: sessionID,
		userID:    userID,
		botID:     bot.ID,
		driver:    driver,
		kind:      kind,
	}
	m.putBackend(sessionID, bf)
	_ = m.upsertSessionEnv(ctx, userID, sessionID, botruntime.HandlePatch(kind, "", ""))
	slog.Info("ensureBotFastBackend",
		"sessionId", sessionID,
		"userId", userID,
		"botId", bot.ID,
		"kind", kind,
		"protocol", cfg.Protocol,
		"model", cfg.Model,
	)
	return bf, nil
}

func (b *botFastBackend) RunPrompt(ctx context.Context, run promptRun) error {
	if b == nil || !b.Alive() {
		return errBackendNotReady
	}
	// 与 Cursor 同款：续写库内最大 item 下标，避免从 0 重开把 item.completed 合并进旧槽、执行页看不到本轮工具。
	b.m.seedACPTranscriptFromSnapshot(ctx, b.sessionID, run.Snapshot)
	text := strings.TrimSpace(run.Job.Text)
	if text == "" {
		text = strings.TrimSpace(promptTextFromPayload(run.Payload))
	}
	beat := jobBeat(run.Job)
	skipUserBubble := metaBool(run.Job.Metadata, "steer_replay")
	if !skipUserBubble && text != "" {
		_ = b.m.pushACPUserPromptMessage(b.sessionID, b.userID, text, beat)
	}
	// 快机不拉工作区；盖掉「连接工作环境」，进入真实调模型阶段。
	b.m.pushQueryProgress(b.sessionID, b.userID, "calling_model")
	host := &botFastHost{m: b.m, sessionID: b.sessionID, userID: b.userID, botID: b.botID}
	err := botruntime.RunTurn(ctx, b.driver, host, text, beat)
	if task, ok := b.m.takeLive(b.sessionID); ok {
		// 快机占着唯一的实时连接。先放开，再把同一条会话交给活会话看画面。
		if b.driver != nil {
			b.driver.Close()
			b.driver = nil
		}
		if liveErr := b.m.startBoundLive(ctx, b.userID, b.sessionID, task); liveErr != nil {
			_ = host.Reply(ctx, map[string]any{
				"kind": agentlooptools.ReplyKindText,
				"text": "活会话没有打开：" + liveErr.Error(),
			})
		}
	}
	// Realtime 粘连会话坏了就丢掉驱动，下次开口重新 dial，不在死连接上续跑。
	if b.driver != nil && botruntime.IsRealtimeSessionDead(err) {
		b.Close("realtime_session_dead")
	}
	return err
}

type botFastHost struct {
	m         *Manager
	sessionID string
	userID    string
	botID     string
}

func (h *botFastHost) Reply(ctx context.Context, data map[string]any) error {
	if h == nil || h.m == nil {
		return errors.New("no manager")
	}
	if data == nil {
		data = map[string]any{}
	}
	kind := strings.ToLower(strings.TrimSpace(stringValue(data["kind"], "")))
	if kind == "" {
		kind = strings.ToLower(strings.TrimSpace(stringValue(data["type"], "")))
	}
	if kind == agentlooptools.ReplyKindForm {
		return h.replyForm(ctx, data)
	}
	h.m.pushChannelReply(h.sessionID, h.userID, data)
	return nil
}

// replyForm 与 agentloop Reply type=form 同形：登记待决策并推带 callId 的 channel.reply。
func (h *botFastHost) replyForm(ctx context.Context, data map[string]any) error {
	sess, ok := h.m.sessionInfo(h.sessionID)
	if !ok {
		attached, err := h.m.AttachSession(ctx, app.SessionAttachRequest{
			UserID:    h.userID,
			SessionID: h.sessionID,
			Mode:      app.SessionAttachHeadless,
		})
		if err != nil {
			return err
		}
		sess = attached
	}
	tc, err := h.m.hostToolContext(ctx, h.sessionID, sess)
	if err != nil {
		return err
	}
	title := strings.TrimSpace(stringValue(data["title"], ""))
	caption := strings.TrimSpace(stringValue(data["text"], ""))
	questions := formQuestionsFromReply(data)
	if len(questions) == 0 {
		q := title
		if q == "" {
			q = caption
		}
		if q == "" {
			return errors.New("form Reply needs questions or title/text")
		}
		questions = []any{map[string]any{"question": q}}
	}
	if caption != "" && caption != title {
		h.m.pushChannelReply(h.sessionID, h.userID, map[string]any{
			"kind": agentlooptools.ReplyKindText,
			"text": caption,
		})
	}
	_, err = agentlooptools.RegisterForm(ctx, tc, title, questions)
	return err
}

// formQuestionsFromReply 认 questions，或模型误用的 fields。
func formQuestionsFromReply(data map[string]any) []any {
	if data == nil {
		return nil
	}
	if qs, ok := data["questions"].([]any); ok && len(qs) > 0 {
		return qs
	}
	if fields, ok := data["fields"].([]any); ok && len(fields) > 0 {
		return fields
	}
	return nil
}

func (h *botFastHost) Live(_ context.Context, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("Live: text is required")
	}
	if h == nil || h.m == nil {
		return errors.New("live unavailable")
	}
	h.m.queueLive(h.sessionID, text)
	return nil
}

func (h *botFastHost) AskWorker(ctx context.Context, request string) (string, error) {
	request = strings.TrimSpace(request)
	if request == "" {
		return "", errors.New("AskWorker: request is required")
	}
	if h.m == nil || h.m.life == nil {
		return "", errors.New("long task unavailable")
	}
	sid, err := h.m.life.OpenWorker(ctx, h.userID, h.sessionID, "")
	if err != nil {
		return "", err
	}
	if _, err := h.m.sessionOps(h.sessionID).Wake(ctx, h.userID, agentlooptools.SessionPromptParams{SessionID: sid, Text: request}); err != nil {
		return sid, err
	}
	return sid, nil
}

func (h *botFastHost) ListSessions(ctx context.Context) ([]map[string]any, error) {
	ops := h.m.sessionOps(h.sessionID)
	return ops.List(ctx, h.userID, agentlooptools.SessionListParams{})
}

func (h *botFastHost) ViewSession(ctx context.Context, sessionID string) (map[string]any, error) {
	ops := h.m.sessionOps(h.sessionID)
	return ops.View(ctx, h.userID, agentlooptools.SessionViewParams{SessionID: sessionID})
}

func (h *botFastHost) WakeSession(ctx context.Context, sessionID, text string) error {
	ops := h.m.sessionOps(h.sessionID)
	_, err := ops.Wake(ctx, h.userID, agentlooptools.SessionPromptParams{SessionID: sessionID, Text: text})
	return err
}

func (h *botFastHost) AppendSession(ctx context.Context, sessionID, text string) error {
	ops := h.m.sessionOps(h.sessionID)
	_, err := ops.Append(ctx, h.userID, agentlooptools.SessionPromptParams{SessionID: sessionID, Text: text})
	return err
}

func (h *botFastHost) Emit(ctx context.Context, name string, args map[string]any) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("emit name required")
	}
	payload := map[string]any{}
	for k, v := range args {
		if k == "name" {
			continue
		}
		payload[k] = v
	}
	_, err := h.m.EmitEvent(ctx, h.sessionID, app.EventRequest{Event: name, Payload: payload})
	return err
}

func (h *botFastHost) LoadEnv(ctx context.Context) (map[string]string, error) {
	env, err := h.m.store.GetSessionOverrideEnv(ctx, h.userID, h.sessionID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if env == nil {
		env = map[string]string{}
	}
	return env, nil
}

func (h *botFastHost) SaveEnv(ctx context.Context, patch map[string]string) error {
	return h.m.upsertSessionEnv(ctx, h.userID, h.sessionID, patch)
}

func (h *botFastHost) NotePhase(_ context.Context, phase, detail string) {
	if h == nil || h.m == nil {
		return
	}
	phase = strings.TrimSpace(phase)
	if phase == "" {
		return
	}
	if d := strings.TrimSpace(detail); d != "" {
		h.m.pushQueryProgress(h.sessionID, h.userID, phase, d)
		return
	}
	h.m.pushQueryProgress(h.sessionID, h.userID, phase)
}

func (h *botFastHost) NoteToolStart(_ context.Context, callID, name string, input map[string]any) {
	if h == nil || h.m == nil {
		return
	}
	h.m.emitBotFastToolUse(h.sessionID, h.userID, callID, name, input)
}

func (h *botFastHost) NoteToolResult(_ context.Context, callID, name, output string, failed bool, durationMs int) {
	if h == nil || h.m == nil {
		return
	}
	h.m.emitBotFastToolResult(h.sessionID, h.userID, callID, name, output, failed, durationMs)
}

func (h *botFastHost) Duty() string {
	env, err := h.m.store.GetSessionOverrideEnv(context.Background(), h.userID, h.sessionID)
	if err != nil || env == nil {
		return ""
	}
	return strings.TrimSpace(env[kernel.KeyPromptSessionRules])
}

func (h *botFastHost) MemorySummary() string {
	return ""
}

func (m *Manager) upsertSessionEnv(ctx context.Context, userID, sessionID string, patch map[string]string) error {
	if m == nil || m.store == nil || len(patch) == 0 {
		return nil
	}
	return m.store.UpsertSessionOverrideEnv(ctx, userID, sessionID, patch)
}

func (m *Manager) botFastEligible(ctx context.Context, sessionID, userID string) (store.Bot, bool) {
	if m == nil || m.store == nil {
		return store.Bot{}, false
	}
	bot, err := m.store.GetBotBySession(ctx, userID, sessionID)
	if err != nil {
		return store.Bot{}, false
	}
	return bot, bot.FastMode
}

// emitBotFastToolUse 快机工具起势：状态行 + tool_use item（与 ACP 同形，执行页可渲染）。
func (m *Manager) emitBotFastToolUse(sessionID, userID, toolCallID, name string, input any) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	toolCallID = strings.TrimSpace(toolCallID)
	name = strings.TrimSpace(name)
	if sessionID == "" || toolCallID == "" || name == "" {
		return
	}
	m.noteSessionToolUse(sessionID, userID, toolCallID)
	m.pushQueryProgress(sessionID, userID, "executing_tools", name)
	action, index := m.beginOrUpdateACPToolUse(sessionID, toolCallID)
	msg := acpToolUseMessage(toolCallID, name, input, time.Now().UTC().Format(time.RFC3339Nano))
	data := map[string]any{
		"itemId": "tool-use:" + toolCallID, "index": index, "itemKind": "tool_use", "message": msg,
	}
	if action == "message_added" {
		_ = m.pushEnvelope(sessionID, m.itemEmitBase(sessionID, userID, "", "main", "delta", TypeItemStarted, data))
	}
	_ = m.pushEnvelope(sessionID, m.itemEmitBase(sessionID, userID, "", "main", "delta", TypeItemCompleted, data))
}

// emitBotFastToolResult 快机工具收口：tool_result item。
func (m *Manager) emitBotFastToolResult(sessionID, userID, toolCallID, name, output string, failed bool, durationMs int) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	toolCallID = strings.TrimSpace(toolCallID)
	if sessionID == "" || toolCallID == "" {
		return
	}
	_ = name
	if durationMs < 0 {
		durationMs = 0
	}
	action, index := m.beginOrUpdateACPToolResult(sessionID, toolCallID)
	msg := acpToolResultMessage(toolCallID, output, failed, durationMs)
	data := map[string]any{
		"itemId": "tool-result:" + toolCallID, "index": index, "itemKind": "tool_result", "message": msg,
	}
	if action == "message_added" {
		_ = m.pushEnvelope(sessionID, m.itemEmitBase(sessionID, userID, "", "main", "delta", TypeItemStarted, data))
	}
	_ = m.pushEnvelope(sessionID, m.itemEmitBase(sessionID, userID, "", "main", "delta", TypeItemCompleted, data))
}
