package bots

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"

	"github.com/google/uuid"
)

const (
	channelScheduled  = "scheduled"
	defaultWakeAfter  = 6 * time.Hour // 缺省工作闹钟；急件靠插件、工人或用户提前叫醒
	tickInterval      = 2 * time.Second
	wakeBeat          = "wake"
	dreamBeat         = "dream"
	wakeBlockTaskPref = "task:"
)

var (
	errAssistantSleep   = errors.New("session.sleep is for the assistant session")
	errAssistantDuty    = errors.New("session.duty is for the assistant session")
	errAssistantCron    = errors.New("session.cron is for the assistant session")
	errDreamOnAssistant = errors.New("dream runs on the standing dream session")
	errPaused           = errors.New("assistant is paused")
	errBadUntil         = errors.New("until must be RFC3339")
	// ErrNotAssistantSession append/wake 忙回写只认助手本尊。
	ErrNotAssistantSession = errors.New("not an assistant session")
)

// DreamBaseline 做梦长任务的系统提示。步骤在插件唤醒词里；这里只定这条会话的角色。
const DreamBaseline = `You are this assistant's standing dream session. This turn's user message is the agenda: read sessions, then write skills, duty, AGENTS.md, and Notes. Finish when those writes are done. Reply only when the agenda asks for a form.`

// WorkerBaseline 工人会话的系统提示。任务正文由 WakeSession 传入。
const WorkerBaseline = `You are a worker session for this assistant. Carry out the task in this session. Write the conclusion in this session; the assistant reads it with ViewSession.`

const standingWakeText = "继续岗位职责"

type pendingSleep struct {
	user    string
	payload map[string]any
}

// Start 认领到期的助手醒来。
func (m *Module) Start(ctx context.Context) error {
	go m.run(ctx)
	return nil
}

func (m *Module) run(ctx context.Context) {
	if m.ctx == nil || m.ctx.Store == nil || m.ctx.Runtime == nil {
		return
	}
	slog.Info("assistant life started")
	m.tick(ctx)
	t := time.NewTicker(tickInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			slog.Info("assistant life stopped")
			return
		case <-t.C:
			m.tick(ctx)
		}
	}
}

func (m *Module) tick(ctx context.Context) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	rows, err := m.ctx.Store.ListDueBots(ctx, now)
	if err != nil {
		slog.Warn("assistant wake list", "err", err)
		return
	}
	for _, b := range rows {
		if _, ok := m.kickScheduled(ctx, b); !ok {
			continue
		}
		// 投递成功后再清工作钟；未投成则保持到期，下一 tick 再试。
		if _, err := m.ctx.Store.SetBotWakeAt(ctx, b.OwnerUserID, b.ID, ""); err != nil {
			slog.Warn("assistant clear due wake", "botId", b.ID, "err", err)
		}
	}
}

// kickScheduled 空闲则 EnqueuePrompt（channel 内分 BotServe / Cursor）；忙则跳过。
// 成功返回入队 beat；调用方清工作钟。
func (m *Module) kickScheduled(ctx context.Context, b store.Bot) (beat string, ok bool) {
	if m.ctx == nil || m.ctx.Runtime == nil {
		return "", false
	}
	sid := strings.TrimSpace(b.SessionID)
	if sid == "" {
		return "", false
	}
	if m.ctx.Runtime.IsSessionTurnRunning(sid) {
		return "", false
	}
	botID := strings.TrimSpace(b.ID)
	if botID == "" {
		return "", false
	}
	m.wakeMu.Lock()
	if m.waking == nil {
		m.waking = map[string]struct{}{}
	}
	if _, busy := m.waking[botID]; busy {
		m.wakeMu.Unlock()
		return "", false
	}
	m.waking[botID] = struct{}{}
	m.wakeMu.Unlock()
	defer func() {
		m.wakeMu.Lock()
		delete(m.waking, botID)
		m.wakeMu.Unlock()
	}()

	now := time.Now().UTC()
	text, beat := pickScheduled(b, now)
	if beat == "" {
		return "", false
	}
	runID, err := m.ctx.Runtime.EnqueuePrompt(ctx, app.PromptEnqueueRequest{
		UserID:      b.OwnerUserID,
		SessionID:   sid,
		ChannelType: channelScheduled,
		EventID:     uuid.NewString(),
		Text:        text,
		Beat:        beat,
	})
	if err != nil {
		slog.Warn("assistant scheduled enqueue", "sessionId", sid, "beat", beat, "err", err)
		return "", false
	}
	if strings.TrimSpace(runID) == "" {
		return "", false
	}
	slog.Info("assistant scheduled", "sessionId", sid, "beat", beat)
	return beat, true
}

// Duty 把岗位职责写回本尊会话的 PROMPT_SESSION_RULES。
// 本尊会话直接写；名下长任务（做梦）写到本尊，不写进长任务自己的环境。
// 正文取 payload.text；旧 Emit 也曾用 payload.duty。空正文直接拒绝，避免误清站立职责。
func (m *Module) Duty(ctx context.Context, user, sessionID string, payload map[string]any) error {
	if m.ctx == nil || m.ctx.Store == nil {
		return errors.New("store is required")
	}
	b, err := m.assistantOfSession(ctx, user, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return errAssistantDuty
	}
	if err != nil {
		return err
	}
	text := ""
	if payload != nil {
		text = strings.TrimSpace(anyString(payload["text"]))
		if text == "" {
			text = strings.TrimSpace(anyString(payload["duty"]))
		}
	}
	if text == "" {
		return errors.New("session.duty text is required")
	}
	return m.writeDuty(ctx, user, b.SessionID, text)
}

// assistantOfSession 本尊会话或名下长任务对应的助手行。都不是则 sql.ErrNoRows。
func (m *Module) assistantOfSession(ctx context.Context, user, sessionID string) (store.Bot, error) {
	b, err := m.ctx.Store.GetBotBySession(ctx, user, sessionID)
	if err == nil {
		return b, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return store.Bot{}, err
	}
	botID, idErr := m.ctx.Store.SessionBotID(ctx, user, sessionID)
	if idErr != nil {
		return store.Bot{}, idErr
	}
	if strings.TrimSpace(botID) == "" {
		return store.Bot{}, sql.ErrNoRows
	}
	return m.ctx.Store.GetBot(ctx, user, botID)
}

// Cron 登记 / 改 / 删站立周期唤醒；立刻写入并重拨 next_wake_at。paused 拒绝。
func (m *Module) Cron(ctx context.Context, user, sessionID string, payload map[string]any) error {
	if m.ctx == nil || m.ctx.Store == nil {
		return errors.New("store is required")
	}
	user, sessionID = strings.TrimSpace(user), strings.TrimSpace(sessionID)
	if user == "" || sessionID == "" {
		return errors.New("session id is required")
	}
	b, err := m.ctx.Store.GetBotBySession(ctx, user, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return errAssistantCron
	}
	if err != nil {
		return err
	}
	if b.Status == store.BotStatusPaused {
		return errPaused
	}
	if m.isBotMigrating(b.ID) {
		return errWorkspaceMigrating
	}
	clear, entry, err := parseCron(payload)
	if err != nil {
		return err
	}
	if clear {
		_, err = m.ctx.Store.ClearBotWakeCron(ctx, user, b.ID)
		return err
	}
	_, err = m.ctx.Store.UpsertBotWakeCron(ctx, user, b.ID, entry)
	return err
}

// Sleep 模型设定：覆盖 assistant 唤醒词块并定模型侧闹钟；插件设定块不动。普通会话失败返回。
func (m *Module) Sleep(ctx context.Context, user, sessionID string, payload map[string]any) error {
	if m.ctx == nil || m.ctx.Store == nil {
		return errors.New("store is required")
	}
	b, err := m.ctx.Store.GetBotBySession(ctx, user, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return errAssistantSleep
	}
	if err != nil {
		return err
	}
	until, text, cancel, err := parseSleep(payload)
	if err != nil {
		return err
	}
	m.clearPendingSleep(sessionID)
	if cancel {
		_, err = m.ctx.Store.CancelAssistantWake(ctx, user, b.ID, time.Now().UTC().Add(defaultWakeAfter).Format(time.RFC3339Nano))
		return err
	}
	_, err = m.ctx.Store.ReplaceBotWakeBlock(ctx, user, b.ID, store.WakeBlockAssistant, text, until)
	return err
}

// StageSleep 回合进行中只暂存 sleep；turn 结束后 CommitSleep 再写入，seconds 从提交时刻起算。
// 同回合多次 sleep 后写覆盖暂存（模型块是覆盖语义）。
func (m *Module) StageSleep(ctx context.Context, user, sessionID string, payload map[string]any) error {
	if m.ctx == nil || m.ctx.Store == nil {
		return errors.New("store is required")
	}
	sessionID = strings.TrimSpace(sessionID)
	user = strings.TrimSpace(user)
	if sessionID == "" || user == "" {
		return errors.New("session id is required")
	}
	if _, err := m.ctx.Store.GetBotBySession(ctx, user, sessionID); errors.Is(err, sql.ErrNoRows) {
		return errAssistantSleep
	} else if err != nil {
		return err
	}
	if _, _, _, err := parseSleep(payload); err != nil {
		return err
	}
	cp := map[string]any{}
	for k, v := range payload {
		cp[k] = v
	}
	m.sleepMu.Lock()
	defer m.sleepMu.Unlock()
	if m.pendingSleep == nil {
		m.pendingSleep = map[string]pendingSleep{}
	}
	m.pendingSleep[sessionID] = pendingSleep{user: user, payload: cp}
	return nil
}

// AppendWake 有事醒：追加本通道唤醒词块并立刻 kick；不改 next_wake_at（定时闹钟仍由 sleep/cron 管）。
// 忙则块留下，收工 EnsureWake / CommitSleep 见急件再续。paused 拒绝。
func (m *Module) AppendWake(ctx context.Context, user, sessionID, channel, text string) error {
	if m.ctx == nil || m.ctx.Store == nil {
		return errors.New("store is required")
	}
	user, sessionID = strings.TrimSpace(user), strings.TrimSpace(sessionID)
	channel, text = strings.TrimSpace(channel), strings.TrimSpace(text)
	if user == "" || sessionID == "" {
		return errors.New("session id is required")
	}
	if channel == "" {
		return errors.New("channel is required")
	}
	if text == "" {
		return nil
	}
	b, err := m.ctx.Store.GetBotBySession(ctx, user, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotAssistantSession
	}
	if err != nil {
		return err
	}
	if b.Status == store.BotStatusPaused {
		return errPaused
	}
	if m.isBotMigrating(b.ID) {
		return errWorkspaceMigrating
	}
	b, err = m.ctx.Store.AppendBotWakeBlock(ctx, user, b.ID, channel, text, "")
	if err != nil {
		return err
	}
	if beat, ok := m.kickScheduled(ctx, b); ok && beat == wakeBeat {
		m.clearWakeAtIfDue(ctx, b)
	}
	return nil
}

// clearWakeAtIfDue 有事踢醒成功后：若工作钟已到期则清掉，避免 tick 再投一枪；未来工作钟不动。
func (m *Module) clearWakeAtIfDue(ctx context.Context, b store.Bot) {
	if m.ctx == nil || m.ctx.Store == nil {
		return
	}
	if !store.WakeAtDue(b.NextWakeAt, time.Now().UTC()) {
		return
	}
	if _, err := m.ctx.Store.SetBotWakeAt(ctx, b.OwnerUserID, b.ID, ""); err != nil {
		slog.Warn("assistant clear due after kick", "botId", b.ID, "err", err)
	}
}

const dueWakeLabel = "到期唤醒："

// CarryDueWake 用户开口：把已到期的唤醒词接到正文后，并清掉这些块。
// 非 assistant 块到期；assistant 块与工作钟仅在钟点已到时带走，未到期的承诺跟进留着。
// 本期 cron 文案一并带上；工作钟已到时清掉这次闹钟再按 cron 重拨。
// 非本尊返回 ErrNotAssistantSession，正文原样返回。
func (m *Module) CarryDueWake(ctx context.Context, user, sessionID, userText string) (string, error) {
	if m.ctx == nil || m.ctx.Store == nil {
		return userText, errors.New("store is required")
	}
	user, sessionID = strings.TrimSpace(user), strings.TrimSpace(sessionID)
	if user == "" || sessionID == "" {
		return userText, errors.New("session id is required")
	}
	b, err := m.ctx.Store.GetBotBySession(ctx, user, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return userText, ErrNotAssistantSession
	}
	if err != nil {
		return userText, err
	}
	now := time.Now().UTC()
	workDue := store.WakeAtDue(b.NextWakeAt, now)
	due, kept := store.DueWakeParts(b.WakeText, workDue)
	focus := store.MergeWakeFocus(store.RenderWakeBlocks(due), store.DueCronFocus(b.WakeCron, now))
	if strings.TrimSpace(focus) == "" {
		return userText, nil
	}
	next := b.NextWakeAt
	if workDue {
		next = ""
	}
	if _, err := m.ctx.Store.SetBotWake(ctx, user, b.ID, next, store.EncodeWakeBlocks(kept)); err != nil {
		return userText, err
	}
	if workDue {
		if _, err := m.ctx.Store.ArmBotWakeFromCron(ctx, user, b.ID); err != nil {
			return userText, err
		}
	}
	userText = strings.TrimSpace(userText)
	body := dueWakeLabel + "\n" + focus
	if userText == "" {
		return body, nil
	}
	return userText + "\n\n" + body, nil
}

// ConsumeScheduled 开 wake 回合：合并焦点后清空工作块与工作钟，按 cron 重拨工作钟。
// 非本尊返回 ErrNotAssistantSession。dream 打到本尊返回 errDreamOnAssistant，不改工作钟。
func (m *Module) ConsumeScheduled(ctx context.Context, user, sessionID, channel, promptText, enqueueBeat string) (text, beat string, err error) {
	if m.ctx == nil || m.ctx.Store == nil {
		return "", "", errors.New("store is required")
	}
	user, sessionID = strings.TrimSpace(user), strings.TrimSpace(sessionID)
	channel = strings.TrimSpace(channel)
	enqueueBeat = strings.TrimSpace(enqueueBeat)
	if user == "" || sessionID == "" {
		return "", "", errors.New("session id is required")
	}
	if channel == "" {
		channel = channelScheduled
	}
	b, err := m.ctx.Store.GetBotBySession(ctx, user, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNotAssistantSession
	}
	if err != nil {
		return "", "", err
	}
	if enqueueBeat == dreamBeat {
		return "", "", errDreamOnAssistant
	}
	now := time.Now().UTC()
	merged := store.MergeWakeFocus(store.BotWakeFocus(b.WakeText), wakeFocusFromPrompt(promptText))
	merged = store.MergeWakeFocus(merged, store.DueCronFocus(b.WakeCron, now))
	_ = channel
	if _, err := m.ctx.Store.ClearBotWake(ctx, user, b.ID); err != nil {
		return "", "", err
	}
	if _, err := m.ctx.Store.ArmBotWakeFromCron(ctx, user, b.ID); err != nil {
		return "", "", err
	}
	return wakePrompt(merged), wakeBeat, nil
}

// AllowDream 做梦回合只开在长任务上。本尊会话失败返回。
func (m *Module) AllowDream(ctx context.Context, user, sessionID string) error {
	if m.ctx == nil || m.ctx.Store == nil {
		return errors.New("store is required")
	}
	user, sessionID = strings.TrimSpace(user), strings.TrimSpace(sessionID)
	if user == "" || sessionID == "" {
		return errors.New("session id is required")
	}
	_, err := m.ctx.Store.GetBotBySession(ctx, user, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return errDreamOnAssistant
}

// wakeFocusFromPrompt 从 scheduled 入队正文取出焦点段；岗位续跑句不算焦点。
func wakeFocusFromPrompt(promptText string) string {
	text := strings.TrimSpace(promptText)
	if text == "" || text == standingWakeText {
		return ""
	}
	prefix := standingWakeText + "\n本轮焦点："
	if strings.HasPrefix(text, prefix) {
		return strings.TrimSpace(strings.TrimPrefix(text, prefix))
	}
	return text
}

// pickScheduled 选入队 beat：急件、工作钟到期或有焦点的有事踢醒 → wake。
func pickScheduled(b store.Bot, now time.Time) (text, beat string) {
	workDue := store.WakeAtDue(b.NextWakeAt, now)
	urgent := hasUrgentWakeBlocks(b.WakeText)
	focus := store.MergeWakeFocus(store.BotWakeFocus(b.WakeText), store.DueCronFocus(b.WakeCron, now))
	if urgent || workDue {
		return wakePrompt(focus), wakeBeat
	}
	if strings.TrimSpace(focus) != "" {
		return wakePrompt(focus), wakeBeat
	}
	return "", ""
}

// NextPark 收工挂起：下一工作钟与到点应开的 wake。做梦由做梦插件另开长任务。
func (m *Module) NextPark(ctx context.Context, user, sessionID string) (time.Time, string, error) {
	if m.ctx == nil || m.ctx.Store == nil {
		return time.Time{}, "", errors.New("store is required")
	}
	user, sessionID = strings.TrimSpace(user), strings.TrimSpace(sessionID)
	if user == "" || sessionID == "" {
		return time.Time{}, "", errors.New("session id is required")
	}
	b, err := m.ctx.Store.GetBotBySession(ctx, user, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, "", ErrNotAssistantSession
	}
	if err != nil {
		return time.Time{}, "", err
	}
	until, beat := nextPark(b, time.Now().UTC())
	return until, beat, nil
}

// nextPark 收工挂起时刻与到点 beat。只看工作钟。
func nextPark(b store.Bot, now time.Time) (until time.Time, beat string) {
	wakeT, wakeOK := parseAlarmTime(b.NextWakeAt)
	workDue := store.WakeAtDue(b.NextWakeAt, now)
	urgent := hasUrgentWakeBlocks(b.WakeText)

	if urgent || workDue {
		_, beat = pickScheduled(b, now)
		if workDue && wakeOK {
			until = wakeT
		}
		if until.IsZero() {
			until = now
		}
		return until.UTC(), beat
	}
	if wakeOK {
		return wakeT.UTC(), wakeBeat
	}
	return time.Time{}, ""
}

func parseAlarmTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t, err = time.Parse(time.RFC3339, raw)
	}
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

func hasUrgentWakeBlocks(raw string) bool {
	for k, v := range store.ParseWakeBlocks(raw) {
		if strings.TrimSpace(v) == "" {
			continue
		}
		if strings.TrimSpace(k) == store.WakeBlockAssistant {
			continue
		}
		return true
	}
	return false
}

// CommitSleep 把本回合暂存的 sleep 写入 bots；无暂存则直接返回。
func (m *Module) CommitSleep(ctx context.Context, user, sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	user = strings.TrimSpace(user)
	m.sleepMu.Lock()
	pending, ok := m.pendingSleep[sessionID]
	if ok {
		delete(m.pendingSleep, sessionID)
	}
	m.sleepMu.Unlock()
	if !ok {
		return nil
	}
	if user == "" {
		user = pending.user
	}
	return m.Sleep(ctx, user, sessionID, pending.payload)
}

func (m *Module) clearPendingSleep(sessionID string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	m.sleepMu.Lock()
	defer m.sleepMu.Unlock()
	delete(m.pendingSleep, sessionID)
}

// ClearStagedSleep 丢掉本回合暂存的 session.sleep（用户开口打断收工）。
func (m *Module) ClearStagedSleep(sessionID string) {
	m.clearPendingSleep(sessionID)
}

// ReportTask 长任务回合结束后给本尊写 task:<sessionID> 唤醒块并把闹钟拨到现在，与IM入站同一条 tick → ConsumeScheduled 链路。
// 正文带 ViewSession id。kind 为 kernel.TaskReportEnded / TaskReportStopped / TaskReportMaxTurns / TaskReportFailed。
func (m *Module) ReportTask(ctx context.Context, user, sessionID, kind string) error {
	if m.ctx == nil || m.ctx.Store == nil || m.ctx.Runtime == nil {
		return nil
	}
	user, sessionID = strings.TrimSpace(user), strings.TrimSpace(sessionID)
	if user == "" || sessionID == "" {
		return nil
	}
	if _, err := m.ctx.Store.GetBotBySession(ctx, user, sessionID); err == nil {
		return nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	botID, err := m.ctx.Store.SessionBotID(ctx, user, sessionID)
	if err != nil || botID == "" {
		return err
	}
	b, err := m.ctx.Store.GetBot(ctx, user, botID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	main := strings.TrimSpace(b.SessionID)
	if main == "" || main == sessionID {
		return nil
	}
	if err := m.AllowWake(ctx, user, main); err != nil {
		slog.Info("assistant task report skipped", "sessionId", sessionID, "err", err)
		return nil
	}
	title := ""
	if rows, err := m.ctx.Store.ListSessionSummariesByIDs(ctx, user, []string{sessionID}); err == nil {
		if row, ok := rows[sessionID]; ok {
			title = strings.TrimSpace(row.Title)
			if title == "" {
				title = strings.TrimSpace(row.FirstPrompt)
			}
		}
	}
	text := taskReportWakeText(kind, sessionID, title)
	// 同一长任务的后一次回报覆盖前一次（结束→停止/轮次上限），不按行累加。
	mainBot, err := m.ctx.Store.ReplaceBotWakeBlock(ctx, user, b.ID, wakeBlockTaskPref+sessionID, text, "")
	if err != nil {
		return err
	}
	if beat, ok := m.kickScheduled(ctx, mainBot); ok && beat == wakeBeat {
		m.clearWakeAtIfDue(ctx, mainBot)
	}
	slog.Info("assistant task report", "sessionId", sessionID, "main", main, "kind", kind)
	return nil
}

// wakePrompt 组装定时醒来的主指令：岗位续跑永远是第一行；sleep/text 只作本轮焦点附注。
// 焦点可空（EnsureWake、空 text 的 sleep）；非空时不替换岗位句，避免临时安排盖住 Session rules。
func wakePrompt(text string) string {
	text = strings.TrimSpace(text)
	base := standingWakeText
	if text != "" && text != standingWakeText {
		base = standingWakeText + "\n本轮焦点：" + text
	}
	return base
}

func taskReportWakeText(kind, sessionID, title string) string {
	sessionID = strings.TrimSpace(sessionID)
	title = strings.TrimSpace(title)
	head := "ViewSession " + sessionID
	switch strings.TrimSpace(kind) {
	case kernel.TaskReportStopped:
		head += " stopped"
	case kernel.TaskReportMaxTurns:
		head += " max_turns"
	case kernel.TaskReportFailed:
		head += " failed"
	}
	head += "。"
	if title != "" {
		return head + title
	}
	return head
}

// EnsureWake 回合结束补工作钟：急件拨到现在；已有保留；否则拨下一档 cron。
func (m *Module) EnsureWake(ctx context.Context, user, sessionID string) error {
	if m.ctx == nil || m.ctx.Store == nil {
		return nil
	}
	b, err := m.ctx.Store.GetBotBySession(ctx, user, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if hasUrgentWakeBlocks(b.WakeText) {
		_, err = m.ctx.Store.SetBotWakeAt(ctx, user, b.ID, now.Format(time.RFC3339Nano))
		return err
	}
	if strings.TrimSpace(b.NextWakeAt) == "" {
		if until := store.NextCronWakeAt(b.WakeCron, now); until != "" {
			_, err = m.ctx.Store.SetBotWakeAt(ctx, user, b.ID, until)
			return err
		}
	}
	return nil
}

// MaybeCompress bot 本尊策略：wake 回合结束且占用达到门闩时，交给压缩模块。
// 不区分 Cursor / AgentLoop；基座适配在 CompressSessionContext 内部。
func (m *Module) MaybeCompress(ctx context.Context, user, sessionID string, used int, beat string) error {
	if m.ctx == nil || m.ctx.Runtime == nil || m.ctx.Store == nil {
		return nil
	}
	beat = strings.TrimSpace(beat)
	if beat != wakeBeat {
		return nil
	}
	if _, err := m.ctx.Store.GetBotBySession(ctx, user, sessionID); err != nil {
		return nil
	}
	if used < kernel.CompactTriggerTokens(kernel.CompactBot) {
		return nil
	}
	return m.ctx.Runtime.CompressSessionContext(ctx, user, sessionID, used)
}

// AllowWake paused / 迁移中的助手拒绝自主入队。
func (m *Module) AllowWake(ctx context.Context, user, sessionID string) error {
	if m.ctx == nil || m.ctx.Store == nil {
		return errors.New("store is required")
	}
	b, err := m.ctx.Store.GetBotBySession(ctx, user, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if b.Status == store.BotStatusPaused {
		return errPaused
	}
	if m.isBotMigrating(b.ID) {
		return errWorkspaceMigrating
	}
	m.syncBaseline(ctx, user, sessionID)
	return nil
}

// AllowTurn 迁移中拒绝本尊与长任务开口。
func (m *Module) AllowTurn(ctx context.Context, user, sessionID string) error {
	if m.ctx == nil || m.ctx.Store == nil {
		return nil
	}
	user, sessionID = strings.TrimSpace(user), strings.TrimSpace(sessionID)
	if user == "" || sessionID == "" {
		return nil
	}
	botID, err := m.ctx.Store.SessionBotID(ctx, user, sessionID)
	if err != nil {
		return err
	}
	if botID == "" {
		return nil
	}
	if m.isBotMigrating(botID) {
		return errWorkspaceMigrating
	}
	return nil
}

// SyncBaseline 本尊会话把平台基线写进当前 env；普通会话直接返回。
func (m *Module) SyncBaseline(ctx context.Context, user, sessionID string) error {
	m.syncBaseline(ctx, user, sessionID)
	return nil
}

func (m *Module) syncBaseline(ctx context.Context, user, sessionID string) {
	if m.ctx == nil || m.ctx.Store == nil {
		return
	}
	if _, err := m.ctx.Store.GetBotBySession(ctx, user, sessionID); err != nil {
		return
	}
	if err := m.writeAssistantBaseline(ctx, user, sessionID); err != nil {
		slog.Warn("assistant baseline", "sessionId", sessionID, "err", err)
	}
}

func parseSleep(payload map[string]any) (until string, text string, cancel bool, err error) {
	if payload == nil {
		payload = map[string]any{}
	}
	text = strings.TrimSpace(anyString(payload["text"]))
	if text == "" {
		text = strings.TrimSpace(anyString(payload["prompt"]))
	}
	if sec, ok := payloadNumber(payload["seconds"]); ok {
		if sec == 0 {
			return "", text, true, nil
		}
		return time.Now().UTC().Add(time.Duration(sec * float64(time.Second))).Format(time.RFC3339Nano), text, false, nil
	}
	raw := strings.TrimSpace(anyString(payload["until"]))
	if raw == "" {
		return time.Now().UTC().Add(defaultWakeAfter).Format(time.RFC3339Nano), text, false, nil
	}
	t, perr := time.Parse(time.RFC3339Nano, raw)
	if perr != nil {
		t, perr = time.Parse(time.RFC3339, raw)
	}
	if perr != nil {
		return "", "", false, errBadUntil
	}
	return t.UTC().Format(time.RFC3339Nano), text, false, nil
}

// parseCron 解析 session.cron：clear 清空全部；expr 空删该 id；否则 upsert。
func parseCron(payload map[string]any) (clear bool, entry store.WakeCronEntry, err error) {
	if payload == nil {
		payload = map[string]any{}
	}
	if v, ok := payload["clear"]; ok {
		switch t := v.(type) {
		case bool:
			if t {
				return true, store.WakeCronEntry{}, nil
			}
		case string:
			if strings.EqualFold(strings.TrimSpace(t), "true") || strings.TrimSpace(t) == "1" {
				return true, store.WakeCronEntry{}, nil
			}
		}
	}
	entry = store.WakeCronEntry{
		ID:   strings.TrimSpace(anyString(payload["id"])),
		Expr: strings.TrimSpace(anyString(payload["expr"])),
		TZ:   strings.TrimSpace(anyString(payload["tz"])),
		Text: strings.TrimSpace(anyString(payload["text"])),
	}
	if entry.ID == "" {
		entry.ID = store.WakeCronDefaultID
	}
	if entry.Expr == "" {
		// 空 expr = 删除该 id
		return false, entry, nil
	}
	if err := store.ValidateWakeCronEntry(entry); err != nil {
		return false, store.WakeCronEntry{}, err
	}
	return false, entry, nil
}

func anyString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	default:
		return ""
	}
}

func payloadNumber(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case jsonNumber:
		n, err := t.Float64()
		return n, err == nil
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return 0, false
		}
		n, err := strconv.ParseFloat(s, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

type jsonNumber interface {
	Float64() (float64, error)
}
