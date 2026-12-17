package channel

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"autoai/agent/internal/agentloop"
	"autoai/agent/internal/bots"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/runner"

	"github.com/google/uuid"
)

const botServeInboxSize = 16

// botServer 本尊常驻 agentloop：冷启动一次后挂起等 inbox / park 闹钟。
type botServer struct {
	sessionID string
	userID    string
	inbox     chan agentloop.BotInput
	cancel    context.CancelFunc
	done      chan struct{}

	scheduledPending atomic.Bool
	turnRunID        atomic.Value // string
	currentBeat      atomic.Value // string
	// bundle 冷启动或设置同步时解析的插件集。用户开口用它投递订阅，不再每轮重解析。
	bundle atomic.Value // botBundleSlot
}

// botBundleSlot 放进 atomic.Value 的已解析插件集。
type botBundleSlot struct {
	bundle kernel.Bundle
}

func (m *Manager) botServersMap() map[string]*botServer {
	if m.botServers == nil {
		m.botServers = map[string]*botServer{}
	}
	return m.botServers
}

// StopBotServe 暂停/删除助手时拆掉常驻 loop。
func (m *Manager) StopBotServe(sessionID string) {
	sessionID = NormalizeSessionID(sessionID)
	if m == nil || sessionID == "" {
		return
	}
	m.mu.Lock()
	bs := m.botServers[sessionID]
	delete(m.botServers, sessionID)
	m.mu.Unlock()
	if bs == nil {
		return
	}
	if bs.cancel != nil {
		bs.cancel()
	}
	select {
	case <-bs.done:
	case <-time.After(5 * time.Second):
	}
}

// botEternalEligible 本尊主会话走永远 loop：非快速模式，且协议不是 Cursor/Realtime。
func (m *Manager) botEternalEligible(ctx context.Context, userID, sessionID string) bool {
	if m == nil || m.store == nil {
		return false
	}
	userID, sessionID = strings.TrimSpace(userID), NormalizeSessionID(sessionID)
	if userID == "" || sessionID == "" {
		return false
	}
	bot, err := m.store.GetBotBySession(ctx, userID, sessionID)
	if err != nil {
		return false
	}
	if bot.FastMode {
		return false
	}
	env, err := m.sessionOverrideEnv(ctx, userID, sessionID)
	if err != nil {
		return true
	}
	proto := strings.ToLower(strings.TrimSpace(env[kernel.KeyModelProtocol]))
	return proto != "cursor" && !kernel.IsRealtimeModelProtocol(proto)
}

// EnsureBotServe 冷启动本尊常驻 loop；已在跑则直接返回。
func (m *Manager) EnsureBotServe(ctx context.Context, userID, sessionID string) error {
	sessionID = NormalizeSessionID(sessionID)
	userID = strings.TrimSpace(userID)
	if m == nil || sessionID == "" || userID == "" {
		return errors.New("session id is required")
	}
	if !m.botEternalEligible(ctx, userID, sessionID) {
		return errBotServeLegacy
	}
	m.mu.Lock()
	if m.botServersMap()[sessionID] != nil {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()

	be, bundle, err := m.coldOpenBotLoop(ctx, userID, sessionID)
	if err != nil {
		return err
	}
	loop, ok := be.(*agentLoopBackend)
	if !ok || loop == nil || loop.sess == nil {
		// 会话 env 未写明协议时才会走到这里；写回 cursor，下次 eligible 直接否。
		if be.Protocol() == backendProtocolCursor {
			_ = m.store.UpsertSessionOverrideEnv(ctx, userID, sessionID, map[string]string{
				kernel.KeyModelProtocol: "cursor",
			})
		}
		be.Close("bot_serve_not_loop")
		return errBotServeLegacy
	}

	serveCtx, cancel := context.WithCancel(context.Background())
	bs := &botServer{
		sessionID: sessionID,
		userID:    userID,
		inbox:     make(chan agentloop.BotInput, botServeInboxSize),
		cancel:    cancel,
		done:      make(chan struct{}),
	}
	bs.bundle.Store(botBundleSlot{bundle: bundle})
	m.mu.Lock()
	if existing := m.botServersMap()[sessionID]; existing != nil {
		m.mu.Unlock()
		cancel()
		return nil
	}
	m.botServersMap()[sessionID] = bs
	m.mu.Unlock()

	go m.runBotServe(serveCtx, bs, loop)
	slog.Info("bot serve started", "sessionId", sessionID, "userId", userID)
	return nil
}

var errBotServeLegacy = errors.New("bot serve not used for this session")

// coldOpenBotLoop 本尊只在第一次（或重启后）走完整加载。
func (m *Manager) coldOpenBotLoop(ctx context.Context, userID, sessionID string) (sessionBackend, kernel.Bundle, error) {
	m.pushQueryProgress(sessionID, userID, "loading_context", "加载会话")
	ctx = m.withTurnProgress(ctx, sessionID, userID)
	if _, err := m.AttachSession(ctx, app.SessionAttachRequest{UserID: userID, SessionID: sessionID, Mode: app.SessionAttachHeadless}); err != nil {
		return nil, kernel.Bundle{}, err
	}
	operDir, err := m.operWorkspaceDir(userID)
	if err != nil {
		return nil, kernel.Bundle{}, err
	}
	desktop.ReportProgress(ctx, "读取会话配置")
	sessionEnv, err := m.sessionOverrideEnv(ctx, userID, sessionID)
	if err != nil {
		return nil, kernel.Bundle{}, err
	}
	desktop.ReportProgress(ctx, "解析插件与模型")
	bundle, err := m.kernel.ResolveSession(ctx, userID, sessionID, sessionEnv)
	if err != nil {
		return nil, kernel.Bundle{}, err
	}
	if sessionEnv, err = m.runTurnStarted(ctx, userID, sessionID, bundle, sessionEnv); err != nil {
		return nil, kernel.Bundle{}, err
	}
	desktop.ReportProgress(ctx, "准备运行时")
	spec, err := m.kernel.BuildRuntimeSpec(ctx, bundle, withSessionPermissionDefaults(sessionEnv), m.platformEnv(userID, sessionID, bundle.Terminal.Workspace))
	if err != nil {
		return nil, kernel.Bundle{}, err
	}
	spec = m.prepareRuntimeSpec(ctx, userID, sessionID, spec)
	runtimeSnapshot, err := m.createRuntimeSnapshot(ctx, sessionID, userID, spec)
	if err != nil {
		return nil, kernel.Bundle{}, err
	}
	desktop.ReportProgress(ctx, "连接工作环境")
	be, err := m.openBackend(ctx, sessionID, userID, operDir, spec, runtimeSnapshot)
	if err != nil {
		return nil, kernel.Bundle{}, err
	}
	return be, bundle, nil
}

func (m *Manager) runBotServe(ctx context.Context, bs *botServer, loop *agentLoopBackend) {
	defer close(bs.done)
	defer func() {
		m.mu.Lock()
		if m.botServers[bs.sessionID] == bs {
			delete(m.botServers, bs.sessionID)
		}
		m.mu.Unlock()
	}()
	sessionID := bs.sessionID
	userID := bs.userID
	sink := func(ev agentloop.Event) error {
		beat, _ := bs.currentBeat.Load().(string)
		data := stampBeatOnEvent(ev.Type, ev.Data, PromptJob{Beat: beat})
		return m.translateAndDeliver(sessionID, userID, nil, runner.Event{
			Type: "agentloop.event",
			Data: map[string]any{
				"type":   ev.Type,
				"kind":   ev.Kind,
				"turnId": ev.TurnID,
				"runId":  ev.RunID,
				"data":   data,
			},
		})
	}
	hooks := agentloop.BotServeHooks{
		TurnTimeout: runner.PromptTimeout(),
		Prepare: func(ctx context.Context, input agentloop.BotInput) (agentloop.BotInput, error) {
			return m.prepareBotServeInput(ctx, bs, input)
		},
		AfterTurn: func(ctx context.Context, beat string) (time.Time, string, error) {
			return m.afterBotServeTurn(ctx, bs, beat)
		},
	}
	err := loop.sess.BotServe(ctx, bs.inbox, hooks, sink)
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.Warn("bot serve exit", "sessionId", sessionID, "err", err)
	} else {
		slog.Info("bot serve stopped", "sessionId", sessionID)
	}
}

func (m *Manager) prepareBotServeInput(ctx context.Context, bs *botServer, input agentloop.BotInput) (agentloop.BotInput, error) {
	sessionID := bs.sessionID
	userID := bs.userID
	beat := strings.TrimSpace(input.Beat)
	runID := uuid.NewString()
	if !m.tryBeginPromptJob(sessionID, runID) {
		// 理论上 serve 串行；若撞车则等一等再占门闩。
		m.waitPromptJobSettled(ctx, sessionID)
		if !m.tryBeginPromptJob(sessionID, runID) {
			return input, errors.New("bot serve turn busy")
		}
	}
	bs.turnRunID.Store(runID)
	m.markSessionRunning(sessionID, userID)
	m.resetPromptTurnStream(sessionID)
	m.resetPromptReplyState(sessionID, beat)
	m.pushQueryProgress(sessionID, userID, "calling_model")

	// 用户开口带上已到期的唤醒词。wake 走整表消费。
	if beat == "" {
		input.Text = m.carryDueWake(ctx, userID, sessionID, input.Text)
	} else if m.life != nil && beat == "wake" {
		text, finalBeat, err := m.life.ConsumeScheduled(ctx, userID, sessionID, "scheduled", input.Text, beat)
		if err == nil {
			input.Text = text
			if finalBeat != "" {
				input.Beat = finalBeat
				beat = finalBeat
			}
		} else if !errors.Is(err, bots.ErrNotAssistantSession) {
			m.endPromptJob(sessionID, runID)
			return input, err
		}
	}
	bs.scheduledPending.Store(false)
	bs.currentBeat.Store(beat)
	m.noteUserSpoke(ctx, userID, sessionID, input.Text, beat)
	return input, nil
}

// refreshBotServeRuntime 把一份已解析的 Bundle 写进常驻 agentloop（含 EnabledPlugins）。
// 冷启动写第一次；之后只在模型或已装插件变更时再写。
func (m *Manager) refreshBotServeRuntime(ctx context.Context, userID, sessionID string, bundle kernel.Bundle, env map[string]string) error {
	loop := m.loopBackend(sessionID)
	if loop == nil || !loop.Alive() || loop.sess == nil {
		return nil
	}
	spec, err := m.kernel.BuildRuntimeSpec(ctx, bundle, withSessionPermissionDefaults(env), m.platformEnv(userID, sessionID, bundle.Terminal.Workspace))
	if err != nil {
		return err
	}
	spec = m.prepareRuntimeSpec(ctx, userID, sessionID, spec)
	return loop.sess.ApplyRuntimeSnapshot(ctx, runner.RuntimeConfigSnapshot{Spec: spec})
}

func (m *Manager) afterBotServeTurn(ctx context.Context, bs *botServer, beat string) (time.Time, string, error) {
	sessionID := bs.sessionID
	userID := bs.userID
	runID, _ := bs.turnRunID.Load().(string)
	defer func() {
		m.endPromptJob(sessionID, runID)
		m.markSessionIdle(sessionID, runID)
		m.pushQueryProgress(sessionID, userID, "idle")
		bs.turnRunID.Store("")
	}()

	if m.life != nil {
		if err := m.life.CommitSleep(ctx, userID, sessionID); err != nil {
			slog.Warn("bot serve commit sleep", "sessionId", sessionID, "err", err)
		}
		if err := m.life.EnsureWake(ctx, userID, sessionID); err != nil {
			slog.Warn("bot serve ensure wake", "sessionId", sessionID, "err", err)
		}
	}
	_ = m.runLifecycle(ctx, userID, sessionID, kernel.EventTurnEnded, map[string]any{
		"channel":     "bot-serve",
		"source":      "bot-serve",
		"beat":        beat,
		"contextUsed": m.sessionContextUsed(sessionID),
	}, false)

	until, parkBeat := m.botNextPark(ctx, userID, sessionID)
	return until, parkBeat, nil
}

// botNextPark 收工挂起：下一工作钟与到点 beat。
func (m *Manager) botNextPark(ctx context.Context, userID, sessionID string) (time.Time, string) {
	if m != nil && m.life != nil {
		until, beat, err := m.life.NextPark(ctx, userID, sessionID)
		if err == nil {
			return until, beat
		}
		if !errors.Is(err, bots.ErrNotAssistantSession) {
			slog.Warn("bot serve next park", "sessionId", sessionID, "err", err)
		}
	}
	if m == nil || m.store == nil {
		return time.Time{}, ""
	}
	b, err := m.store.GetBotBySession(ctx, userID, sessionID)
	if err != nil {
		return time.Time{}, ""
	}
	raw := strings.TrimSpace(b.NextWakeAt)
	if raw == "" {
		return time.Time{}, ""
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t, err = time.Parse(time.RFC3339, raw)
	}
	if err != nil {
		return time.Time{}, ""
	}
	return t.UTC(), "wake"
}

// deliverBotServe 把本尊入站投进常驻 inbox；忙时开口走 Steer，wake 入队等闲。
func (m *Manager) deliverBotServe(ctx context.Context, req app.PromptEnqueueRequest) (string, error) {
	sessionID := NormalizeSessionID(req.SessionID)
	userID := strings.TrimSpace(req.UserID)
	beat := strings.TrimSpace(req.Beat)
	runID := strings.TrimSpace(req.EventID)
	if runID == "" {
		runID = uuid.NewString()
	}
	if err := m.EnsureBotServe(ctx, userID, sessionID); err != nil {
		if errors.Is(err, errBotServeLegacy) {
			return m.startPromptWhenIdle(ctx, PromptItem{
				UserID:      userID,
				SessionID:   sessionID,
				ChannelType: req.ChannelType,
				EventID:     runID,
				Text:        req.Text,
				RawPayload:  req.RawPayload,
				Meta:        req.Meta,
				Beat:        beat,
			})
		}
		return "", err
	}
	m.mu.RLock()
	bs := m.botServers[sessionID]
	m.mu.RUnlock()
	if bs == nil {
		return "", errors.New("bot serve missing after ensure")
	}

	if m.sessionHasActivePromptJob(sessionID) {
		if beat == "" {
			text := m.carryDueWake(ctx, userID, sessionID, req.Text)
			m.enqueueSteer(sessionID, userID, req.ChannelType, text)
			m.pushChannelIngress(sessionID, userID, text)
			return "", nil
		}
		// wake：入 inbox，本轮结束后立刻取。
		m.nudgeBotScheduled(bs, agentloop.BotInput{Text: req.Text, Beat: beat})
		return runID, nil
	}

	input := agentloop.BotInput{Text: req.Text, Beat: beat}
	if beat == "wake" {
		m.nudgeBotScheduled(bs, input)
	} else {
		select {
		case bs.inbox <- input:
		case <-ctx.Done():
			return "", ctx.Err()
		default:
			return "", errors.New("bot serve inbox full")
		}
	}
	m.rememberChannel(sessionID, req.ChannelType)
	return runID, nil
}

// carryDueWake 用户开口附上已到期的唤醒词。非本尊或读取失败时保持原文。
func (m *Manager) carryDueWake(ctx context.Context, userID, sessionID, text string) string {
	if m == nil || m.life == nil {
		return text
	}
	out, err := m.life.CarryDueWake(ctx, userID, sessionID, text)
	if err != nil {
		if !errors.Is(err, bots.ErrNotAssistantSession) {
			slog.Warn("carry due wake", "sessionId", sessionID, "err", err)
		}
		return text
	}
	return out
}

func (m *Manager) nudgeBotScheduled(bs *botServer, input agentloop.BotInput) {
	if bs == nil {
		return
	}
	if !bs.scheduledPending.CompareAndSwap(false, true) {
		return
	}
	if strings.TrimSpace(input.Beat) == "" {
		input.Beat = "wake"
	}
	select {
	case bs.inbox <- input:
	default:
		bs.scheduledPending.Store(false)
		slog.Warn("bot serve scheduled drop", "sessionId", bs.sessionID)
	}
}

// botRuntimeSyncState 一次设置变更的刷新。full 为真时重解析插件并跑 turn.started。
// patch 是尚未写进常驻提示词的会话环境增量（空串表示删除）。
type botRuntimeSyncState struct {
	running bool
	again   bool
	full    bool
	patch   map[string]string
}

// botRuntimeNeedsFullSync 模型服务商或协议变了，常驻运行时要重解析并跑 turn.started。
func botRuntimeNeedsFullSync(changed map[string]string) bool {
	if len(changed) == 0 {
		return false
	}
	_, provider := changed[kernel.KeyModelProviderID]
	_, protocol := changed[kernel.KeyModelProtocol]
	return provider || protocol
}

// SyncBotRuntime 已装插件或用户级模型目录变了：刷新这个 bot 的常驻会话。
func (m *Manager) SyncBotRuntime(ctx context.Context, user, botID string) {
	if m == nil || m.store == nil {
		return
	}
	user, botID = strings.TrimSpace(user), strings.TrimSpace(botID)
	if user == "" || botID == "" {
		return
	}
	bot, err := m.store.GetBot(ctx, user, botID)
	if err != nil || strings.TrimSpace(bot.SessionID) == "" {
		return
	}
	m.kickBotRuntimeSync(user, bot.SessionID, true, nil)
}

// kickBotRuntimeSync 常驻 loop 还在时安排一次刷新。没有 loop 时冷启动会读到已落库的设置。
func (m *Manager) kickBotRuntimeSync(userID, sessionID string, full bool, patch map[string]string) {
	sessionID = NormalizeSessionID(sessionID)
	userID = strings.TrimSpace(userID)
	if m == nil || sessionID == "" || userID == "" || m.loopBackend(sessionID) == nil {
		return
	}
	m.mu.Lock()
	if m.botRuntimeSync == nil {
		m.botRuntimeSync = map[string]*botRuntimeSyncState{}
	}
	st := m.botRuntimeSync[sessionID]
	if st == nil {
		st = &botRuntimeSyncState{}
		m.botRuntimeSync[sessionID] = st
	}
	if full {
		st.full = true
	}
	if len(patch) > 0 {
		if st.patch == nil {
			st.patch = map[string]string{}
		}
		for key, value := range patch {
			st.patch[key] = value
		}
	}
	if st.running {
		st.again = true
		m.mu.Unlock()
		return
	}
	st.running = true
	m.mu.Unlock()
	go m.runBotRuntimeSync(userID, sessionID)
}

func (m *Manager) runBotRuntimeSync(userID, sessionID string) {
	for {
		m.mu.Lock()
		st := m.botRuntimeSync[sessionID]
		var full bool
		var patch map[string]string
		if st != nil {
			full = st.full
			patch = st.patch
			st.full = false
			st.patch = nil
			st.again = false
		}
		m.mu.Unlock()
		ctx := context.Background()
		var err error
		if full {
			err = m.syncBotServeRuntime(ctx, userID, sessionID)
		} else {
			err = m.patchBotServeEnv(sessionID, patch)
		}
		if err != nil {
			slog.Warn("bot runtime sync", "sessionId", sessionID, "full", full, "err", err)
		}
		m.mu.Lock()
		st = m.botRuntimeSync[sessionID]
		if st != nil && st.again {
			m.mu.Unlock()
			continue
		}
		if st != nil {
			st.running = false
		}
		m.mu.Unlock()
		return
	}
}

// syncBotServeRuntime 重解析插件、跑 turn.started、把新 Bundle 写进常驻 loop。
func (m *Manager) syncBotServeRuntime(ctx context.Context, userID, sessionID string) error {
	loop := m.loopBackend(sessionID)
	if loop == nil || !loop.Alive() || m.kernel == nil {
		return nil
	}
	env, err := m.sessionOverrideEnv(ctx, userID, sessionID)
	if err != nil {
		return err
	}
	bundle, err := m.kernel.ResolveSession(ctx, userID, sessionID, env)
	if err != nil {
		return err
	}
	m.rememberBotBundle(sessionID, bundle)
	env, err = m.runTurnStarted(ctx, userID, sessionID, bundle, env)
	if err != nil {
		return err
	}
	return m.refreshBotServeRuntime(ctx, userID, sessionID, bundle, env)
}

// rememberBotBundle 设置同步得到新插件集后，下一句用户开口用这份缓存。
func (m *Manager) rememberBotBundle(sessionID string, bundle kernel.Bundle) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.RLock()
	bs := m.botServers[sessionID]
	m.mu.RUnlock()
	if bs == nil {
		return
	}
	bs.bundle.Store(botBundleSlot{bundle: bundle})
}

// cachedBotBundle 常驻 loop 上一次解析的插件集。
func (m *Manager) cachedBotBundle(sessionID string) (kernel.Bundle, bool) {
	if m == nil {
		return kernel.Bundle{}, false
	}
	sessionID = NormalizeSessionID(sessionID)
	m.mu.RLock()
	bs := m.botServers[sessionID]
	m.mu.RUnlock()
	if bs == nil {
		return kernel.Bundle{}, false
	}
	slot, ok := bs.bundle.Load().(botBundleSlot)
	if !ok {
		return kernel.Bundle{}, false
	}
	return slot.bundle, true
}

// noteUserSpoke 用户开口。常驻已有插件集时只投递其中的 session.user_message 订阅，不重解析。
// 订阅放在后台，用户消息回显不等它。没有常驻缓存时仍走一次解析。
func (m *Manager) noteUserSpoke(ctx context.Context, user, sessionID, text, beat string) {
	if m == nil {
		return
	}
	payload := map[string]any{"text": text}
	if strings.TrimSpace(beat) != "" {
		payload["beat"] = beat
	}
	if bundle, ok := m.cachedBotBundle(sessionID); ok {
		subs := bundle.Subscribers(kernel.EventSessionUserMessage, payload)
		if len(subs) == 0 {
			return
		}
		go func() {
			runCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := m.deliverSubscribers(runCtx, user, sessionID, kernel.EventSessionUserMessage, bundle, payload, false); err != nil {
				slog.Warn("user message subscriber", "sessionId", sessionID, "err", err)
			}
		}()
		return
	}
	_ = m.runLifecycle(ctx, user, sessionID, kernel.EventSessionUserMessage, payload, false)
}

// patchBotServeEnv 会话环境变了、插件集没变：把增量写进常驻提示词。
func (m *Manager) patchBotServeEnv(sessionID string, patch map[string]string) error {
	loop := m.loopBackend(sessionID)
	if loop == nil || !loop.Alive() || len(patch) == 0 {
		return nil
	}
	return loop.sess.MergeRuntimeEnv(patch)
}
