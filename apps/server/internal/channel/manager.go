package channel

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	agentlooptools "autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/bots"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/httpx"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/common/wsx"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/linuxhost"
	"autoai/agent/internal/runner"
	sessionsvc "autoai/agent/internal/session"
	"autoai/agent/internal/voice"

	"github.com/google/uuid"
)

// Manager 维护 Go 侧会话上下文、通道连接、runner 进程与会话事件持久化。
type Manager struct {
	store    *store.Store
	config   config.Config
	mu       sync.RWMutex
	sessions map[string]app.SessionAttachResult
	// backends 会话唯一后端登记（Cursor ACP 或 AgentLoop）；句柄在 Backend 内部。
	backends map[string]sessionBackend
	seq      map[string]int
	// turnStreams 本 turn 流式/翻译态；随 turn 清空。
	turnStreams map[string]*turnStreamState
	// promptAssistantText 本轮助手正文快照，与 turnStreams 解耦，供 concludeCursorPrompt。
	promptAssistantText map[string]string
	// channelConns 已登记通道：web 与插件 listen 同表，按 listen 收全量信封。
	channelConns map[string]*channelConnection
	// lastPromptChannel 本会话最近一次入队的通道名，供表单续接与计划续跑继承。
	lastPromptChannel map[string]string
	// acpNextIndex / acpSessionUsage：跨 turn 保留的 ACP transcript 下标与用量。
	acpNextIndex    map[string]int
	acpSessionUsage map[string]*acpSessionUsageState
	// sessionFilePaths：本会话文件编辑工具改过的路径（Cursor Review 口径；与 DB session_code_changes 同步）。
	sessionFilePaths map[string][]string
	// sessionFileChanges：路径 + 增删行累计（与 sessionFilePaths 同源）。
	sessionFileChanges map[string]*sessionFileChangeState
	// sessionRuntime 当前 turn UI 运行态（query.progress / turn.terminal 维护）。
	sessionRuntime map[string]sessionTurnRuntime
	// pendingSessionMode：turn 进行中需补发 set_mode。
	pendingSessionMode map[string]struct{}
	// pendingPlanExecute：Build 批准后 idle 续跑。
	pendingPlanExecute map[string]struct{}
	// promptCancels 当前 CallStream/RunTurn 取消函数。
	promptCancels map[string]context.CancelFunc
	// askEndedTurn：Cursor 因 session.sleep 收口，终态按 resolved。
	askEndedTurn map[string]bool
	// activePromptJobs 每会话最多一个进行中的 prompt 工人（内存门闩，无 DB 队列）。
	activePromptJobs map[string]string
	// pendingSteers 当前轮 Steer 尚未就绪时暂存的空 Beat 开口；泵在可 Steer 后注入，轮结束后改开新轮。
	pendingSteers map[string][]steerQueued
	steerPumping  map[string]bool
	// resumeAttempts 本进程内每会话已自动续跑次数。
	resumeAttempts map[string]int
	// userStopGen 用户点停止的代数；回合开始时记下，停下后只收口。
	userStopGen map[string]int
	// shuttingDown 停机中：不再入队进程内续跑。
	shuttingDown atomic.Bool
	// recallNotes：已撤回的用户消息正文；Cursor 自带上下文，下一轮提示词开头据此告知模型。
	recallNotes map[string][]string
	// compactNotes：Cursor compact 后下一轮注入的摘要续接，用一轮即清。
	compactNotes map[string]string
	desktop      *desktop.Manager
	linuxHost    *linuxhost.Host
	// hostExec：Cursor 会话 autoai-host 工具执行面。
	hostExec map[string]hostExecTarget
	// pluginActionRunner 插件声明动作执行器（组装期注入，避免 channel → runtimepkg 依赖）。
	pluginActionRunner PluginActionRunnerFunc
	// kernel 插件内核。常驻本尊在冷启动和设置变更时解析，不在每轮开口时解析。
	kernel *kernel.Kernel
	// life 助手本尊的生命：session.sleep / turn.ended / 自主 wake。
	life AssistantLife
	// botServers 本尊常驻 agentloop（永远 loop）；key=sessionId。
	botServers map[string]*botServer
	// botRuntimeSync 设置变更触发的运行时刷新；同一会话串行，进行中再来一次会再跑一轮。
	botRuntimeSync map[string]*botRuntimeSyncState
	// voiceHub 会话级全双工语音媒体面。
	voiceHub *voice.Hub
	// live 绑定桌面的实时活会话。
	live LiveStarter
	// pendingLive 快机本轮记下的活会话任务，回合结束后再打开。
	pendingLive map[string]string
}

// AssistantLife 助手会话的醒来登记与认领门闩。
type AssistantLife interface {
	Sleep(ctx context.Context, user, sessionID string, payload map[string]any) error
	StageSleep(ctx context.Context, user, sessionID string, payload map[string]any) error
	CommitSleep(ctx context.Context, user, sessionID string) error
	Duty(ctx context.Context, user, sessionID string, payload map[string]any) error
	Cron(ctx context.Context, user, sessionID string, payload map[string]any) error
	EnsureWake(ctx context.Context, user, sessionID string) error
	AllowWake(ctx context.Context, user, sessionID string) error
	// AllowTurn 迁移中拒绝本尊与长任务开口。
	AllowTurn(ctx context.Context, user, sessionID string) error
	SyncBaseline(ctx context.Context, user, sessionID string) error
	ReportTask(ctx context.Context, user, sessionID, kind string) error
	MaybeCompress(ctx context.Context, user, sessionID string, used int, beat string) error
	// AllowDream 做梦回合只开在长任务上。本尊会话失败返回。
	AllowDream(ctx context.Context, user, sessionID string) error
	// AppendWake 插件追加本通道唤醒词块；非本尊返回 bots.ErrNotAssistantSession。
	AppendWake(ctx context.Context, user, sessionID, channel, text string) error
	// OpenWorker 把一条会话挂到本尊名下。taskID 为空时分配新 id。
	OpenWorker(ctx context.Context, user, assistantSessionID, taskID string) (string, error)
	// ConsumeScheduled 开 wake 回合时合并入队文案与块表、清空块，返回正文与最终 beat；非本尊返回 bots.ErrNotAssistantSession。
	ConsumeScheduled(ctx context.Context, user, sessionID, channel, promptText, enqueueBeat string) (text, beat string, err error)
	// CarryDueWake 用户开口带上已到期的唤醒词；非本尊返回 bots.ErrNotAssistantSession。
	CarryDueWake(ctx context.Context, user, sessionID, userText string) (string, error)
	// NextPark 收工挂起：下一工作钟与到点 beat（wake）。
	NextPark(ctx context.Context, user, sessionID string) (until time.Time, beat string, err error)
	// ClearStagedSleep 用户纠正打断收工：丢掉本回合暂存的 session.sleep，避免 CommitSleep 仍写入闹钟。
	ClearStagedSleep(sessionID string)
}

// SetKernel 组装期注入插件内核。
func (m *Manager) SetKernel(k *kernel.Kernel) {
	m.kernel = k
}

// SetAssistantLife 组装期注入助手生命。
func (m *Manager) SetAssistantLife(life AssistantLife) {
	m.life = life
}

// PluginActionRunnerFunc 执行插件 manifest 声明的 runtime action：
// 组装期由 main.go 注入 runtimepkg 的 ExecutePluginAction，与 WS 通道、onChange 同一入口。
type PluginActionRunnerFunc func(ctx context.Context, user, sessionID string, call agentlooptools.PluginActionCall) (map[string]any, error)

// SetPluginActionRunner 组装期注入插件动作执行器。
func (m *Manager) SetPluginActionRunner(fn PluginActionRunnerFunc) {
	if m == nil {
		return
	}
	m.pluginActionRunner = fn
}

// runPluginAction 是注入执行器的转发点；未注入（如单测环境）时报错而非 panic。
func (m *Manager) runPluginAction(ctx context.Context, user, sessionID string, call agentlooptools.PluginActionCall) (map[string]any, error) {
	if m == nil || m.pluginActionRunner == nil {
		return nil, errors.New("plugin action runtime is not configured")
	}
	return m.pluginActionRunner(ctx, user, sessionID, call)
}

// sessionTurnRuntime 是会话「当前 turn」精确运行态的快照单元。
// Phase 为空表示当前无 turn 在跑（区别于 runner 进程是否存活）。
type sessionTurnRuntime struct {
	Phase    string
	ToolName string
	TurnID   string
	Updated  time.Time
}

type PromptJob struct {
	Source    string
	UserID    string
	SessionID string
	QueueID   string
	Text      string
	Metadata  map[string]any
	Plan      SessionPlan
	OnEvent   func(runner.Event) error
	Beat      string
}

// NewManager 创建主进程运行时管理器。
func NewManager(st *store.Store, cfg config.Config) *Manager {
	m := &Manager{
		store:               st,
		config:              cfg,
		sessions:            make(map[string]app.SessionAttachResult),
		backends:            make(map[string]sessionBackend),
		seq:                 make(map[string]int),
		turnStreams:         make(map[string]*turnStreamState),
		promptAssistantText: make(map[string]string),
		channelConns:        make(map[string]*channelConnection),
		lastPromptChannel:   make(map[string]string),
		acpNextIndex:        make(map[string]int),
		acpSessionUsage:     make(map[string]*acpSessionUsageState),
		sessionFilePaths:    make(map[string][]string),
		sessionFileChanges:  make(map[string]*sessionFileChangeState),
		sessionRuntime:      make(map[string]sessionTurnRuntime),
		pendingSessionMode:  make(map[string]struct{}),
		pendingPlanExecute:  make(map[string]struct{}),
		promptCancels:       make(map[string]context.CancelFunc),
		activePromptJobs:    make(map[string]string),
		pendingSteers:       make(map[string][]steerQueued),
		steerPumping:        make(map[string]bool),
		resumeAttempts:      make(map[string]int),
		userStopGen:         make(map[string]int),
		recallNotes:         make(map[string][]string),
		compactNotes:        make(map[string]string),
		botRuntimeSync:      make(map[string]*botRuntimeSyncState),
		desktop:             desktop.NewManager(cfg.AgentsRoot),
	}
	m.voiceHub = voice.NewHub(m)
	m.linuxHost = linuxhost.New(m.desktop, cfg.LoopbackHTTPOrigin())
	m.linuxHost.SetPublishPorts(st)
	m.desktop.SetPlatformUnbind(func(userID, deviceID string) {
		m.linuxHost.Destroy(userID, deviceID)
	})
	return m
}

// DesktopManager 返回工作环境管理器。
func (m *Manager) DesktopManager() *desktop.Manager {
	if m == nil {
		return nil
	}
	return m.desktop
}

// LinuxHost 返回内置 Linux 容器宿主（可为 nil）。
func (m *Manager) LinuxHost() *linuxhost.Host {
	if m == nil {
		return nil
	}
	return m.linuxHost
}

// EnsureWorkspace 先按需拉起内置宿主，再就绪工作区（Ensure 并完成插件供给）。
func (m *Manager) EnsureWorkspace(ctx context.Context, userID, deviceID string) (desktop.Desktop, error) {
	if m == nil {
		return nil, errors.New("runtime manager is required")
	}
	return linuxhost.EnsureWorkspace(ctx, m.linuxHost, m.desktop, userID, deviceID)
}

// AllocateBotPublishPort 新建 bot 申请看板预览口；随后 EnsureWorkspace 会把该用户已申请口绑进容器。
func (m *Manager) AllocateBotPublishPort(ctx context.Context, userID, botID string) (int, error) {
	if m == nil || m.linuxHost == nil {
		return 0, nil
	}
	return m.linuxHost.AllocateBotPublishPort(ctx, userID, botID)
}

// EnsureDevice 取得在线设备句柄（可先拉起宿主容器），不做工作区插件供给。
func (m *Manager) EnsureDevice(ctx context.Context, userID, deviceID string) (desktop.Desktop, error) {
	if m == nil {
		return nil, errors.New("runtime manager is required")
	}
	return linuxhost.EnsureDevice(ctx, m.linuxHost, m.desktop, userID, deviceID)
}

// Ensure 实现 runtimepkg desktopEnsurer：等价于 EnsureWorkspace。
func (m *Manager) Ensure(ctx context.Context, userID, deviceID string) (desktop.Desktop, error) {
	return m.EnsureWorkspace(ctx, userID, deviceID)
}

// ReleaseWorkspace 释放工作环境与宿主引用。
func (m *Manager) ReleaseWorkspace(userID, deviceID string) {
	if m == nil {
		return
	}
	linuxhost.ReleaseWorkspace(m.linuxHost, m.desktop, userID, deviceID)
}

// Release 实现 runtimepkg desktopEnsurer。
func (m *Manager) Release(userID, deviceID string) {
	m.ReleaseWorkspace(userID, deviceID)
}

// OnlineTerminals 实现 runtimepkg terminalDirectory：用户在线且具备工作空间能力的终端。
func (m *Manager) OnlineTerminals(userID string) []desktop.TerminalView {
	if m == nil || m.desktop == nil {
		return nil
	}
	return m.desktop.OnlineTerminals(userID)
}

// TerminalLabel 实现 runtimepkg terminalDirectory：终端的展示名。
func (m *Manager) TerminalLabel(userID, deviceID string) string {
	if m == nil || m.desktop == nil {
		return strings.TrimSpace(deviceID)
	}
	return m.desktop.TerminalLabel(userID, deviceID)
}

// EnsurePlatformDesktop 签发/复用指定品类平台票并拉起云桌面容器，返回 live deviceId。
// flavor 空则 Ubuntu（新用户默认种子）。
func (m *Manager) EnsurePlatformDesktop(ctx context.Context, userID, flavor string) (string, error) {
	if m == nil || m.linuxHost == nil {
		return "", errors.New("linux host unavailable")
	}
	return m.linuxHost.EnsureDevice(ctx, userID, flavor)
}

// SetProvisioner 转发到工作环境管理器。
func (m *Manager) SetProvisioner(fn func(ctx context.Context, userID string, d desktop.Desktop) error) {
	if m != nil && m.desktop != nil {
		m.desktop.SetProvisioner(fn)
	}
}

// AttachSession 注册会话上下文，并按模式标记浏览器连接、后台执行或纯记录创建。
func (m *Manager) AttachSession(ctx context.Context, req app.SessionAttachRequest) (app.SessionAttachResult, error) {
	userID := strings.TrimSpace(req.UserID)
	sessionID := NormalizeSessionID(req.SessionID)
	if userID == "" {
		return app.SessionAttachResult{}, errors.New("userId is required")
	}
	created := false
	if sessionID == "" {
		// 新建会话：归属按 userID 单租户。
		sessionID = uuid.NewString()
		created = true
	} else {
		owner, resolveErr := m.store.ResolveSessionOwnerUser(ctx, sessionID)
		switch {
		case resolveErr == nil:
			owner = strings.TrimSpace(owner)
			if owner != userID {
				return app.SessionAttachResult{}, errors.New("session owner mismatch")
			}
		case errors.Is(resolveErr, sql.ErrNoRows):
			created = true
		default:
			return app.SessionAttachResult{}, resolveErr
		}
	}
	mode := strings.TrimSpace(req.Mode)
	switch mode {
	case app.SessionAttachBrowser:
	case app.SessionAttachHeadless:
	case app.SessionAttachRecord:
	default:
		return app.SessionAttachResult{}, errors.New("invalid session attach mode")
	}
	if err := m.store.EnsureSessionOverrideEnv(ctx, userID, sessionID); err != nil {
		return app.SessionAttachResult{}, err
	}
	if len(req.Env) > 0 {
		if err := m.writeAttachEnv(ctx, userID, sessionID, req.Env); err != nil {
			return app.SessionAttachResult{}, err
		}
	}
	// 绑定仍在列表则保留（含助手选中的本机）；缺失/回收/下架品类换成 Ubuntu 云桌面。
	if err := m.migrateSessionWorkspaceDevice(ctx, userID, sessionID); err != nil {
		if created {
			// 本次新建的会话没能绑定工作环境：删掉刚写入的会话行，避免留下用不了的半成品会话。
			if _, delErr := m.store.DeleteSessionData(context.WithoutCancel(ctx), userID, sessionID); delErr != nil {
				slog.Warn("drop session after workspace bind failure", "session", sessionID, "err", delErr)
			}
		}
		return app.SessionAttachResult{}, err
	}
	result := app.SessionAttachResult{SessionID: sessionID, UserID: userID}
	m.mu.Lock()
	m.sessions[sessionID] = result
	m.mu.Unlock()
	if created {
		_ = m.runLifecycle(ctx, userID, sessionID, kernel.EventSessionCreated, map[string]any{"sessionId": sessionID}, false)
	}
	if mode == app.SessionAttachBrowser {
		m.replayPendingPermissions(sessionID, userID)
	}
	return result, nil
}

// writeAttachEnv 写入 AttachSession.Env：平台附着种子（含长任务继承的本尊选择），不走插件写入校验。
func (m *Manager) writeAttachEnv(ctx context.Context, userID, sessionID string, env map[string]string) error {
	return m.store.UpsertSessionOverrideEnv(ctx, userID, sessionID, env)
}

func concreteAttachWorkspaceDevice(env map[string]string) string {
	id := strings.TrimSpace(env[desktop.EnvWorkspaceDevice])
	if id == "" || strings.EqualFold(id, linuxhost.LegacyDockerTerminalID) {
		return ""
	}
	return id
}

// FixSessionWorkspace 会话绑定工作区不可用（删除/回收/下架）时换成 Ubuntu 云桌面并写回会话。
func (m *Manager) FixSessionWorkspace(ctx context.Context, userID, sessionID string) error {
	return m.migrateSessionWorkspaceDevice(ctx, userID, sessionID)
}

// migrateSessionWorkspaceDevice 将旧 docker、空绑定或已失效终端改写为可用 Ubuntu 云桌面。
// 助手本尊创建若已在 Attach Env 写入选定设备，则跳过本函数（见 AttachSession）。
func (m *Manager) migrateSessionWorkspaceDevice(ctx context.Context, userID, sessionID string) error {
	if m == nil || m.linuxHost == nil || m.store == nil || m.desktop == nil {
		return nil
	}
	env, err := m.store.GetSessionOverrideEnv(ctx, userID, sessionID)
	if err != nil {
		return err
	}
	cur := strings.TrimSpace(env[desktop.EnvWorkspaceDevice])
	next, err := m.resolveSessionWorkspaceDevice(ctx, userID, cur)
	if err != nil {
		return err
	}
	if next == "" || next == cur {
		return nil
	}
	label := desktop.PlatformFlavorLabel(desktop.PlatformFlavorUbuntu)
	if name := strings.TrimSpace(m.desktop.TerminalLabel(userID, next)); name != "" {
		label = name
	}
	slog.Info("session workspace rematerialized", "user", userID, "session", sessionID, "from", cur, "to", next)
	return m.store.UpsertSessionOverrideEnv(ctx, userID, sessionID, map[string]string{
		desktop.EnvWorkspaceDevice:  next,
		"WS_WORKSPACE_DEVICE_LABEL": label,
	})
}

// resolveSessionWorkspaceDevice 绑定仍可用则保留/唤醒；缺失或不可拉起则新建 Ubuntu。
func (m *Manager) resolveSessionWorkspaceDevice(ctx context.Context, userID, deviceID string) (string, error) {
	deviceID = strings.TrimSpace(deviceID)
	deviceID = m.linuxHost.MigrateDeviceID(userID, deviceID)
	if deviceID != "" && m.desktop.HasTerminalRecord(userID, deviceID) {
		if !m.linuxHost.Owns(userID, deviceID) {
			return deviceID, nil
		}
		live, handled, err := m.linuxHost.EnsureIfOwned(ctx, userID, deviceID)
		if err == nil && strings.TrimSpace(live) != "" {
			return live, nil
		}
		if !handled {
			return deviceID, nil
		}
	}
	id, err := m.EnsurePlatformDesktop(ctx, userID, desktop.PlatformFlavorUbuntu)
	if err == nil {
		return id, nil
	}
	// 没有 Docker（或云桌面起不来）时，改用用户自己添加且在线的本机 / SSH 终端。
	if local := m.onlineUserWorkspaceDevice(userID); local != "" {
		slog.Info("session workspace falls back to user terminal", "user", userID, "from", deviceID, "to", local, "cloudErr", err)
		return local, nil
	}
	return "", fmt.Errorf("工作环境不可用：Ubuntu 云桌面无法启动（%w）；如不使用 Docker，请添加本机并在该机器上运行 autoai-runtime，待其上线后重试", err)
}

// onlineUserWorkspaceDevice 返回一台在线、可作工作空间、由用户自己添加（非平台云桌面）的终端；没有则空串。
func (m *Manager) onlineUserWorkspaceDevice(userID string) string {
	if m == nil || m.desktop == nil {
		return ""
	}
	views, err := m.desktop.ListTerminals(userID)
	if err != nil {
		return ""
	}
	best := ""
	for _, v := range views {
		if !v.Online || !v.WorkspaceOk || strings.EqualFold(strings.TrimSpace(v.ProvisionedBy), "platform") {
			continue
		}
		if m.linuxHost != nil && m.linuxHost.Owns(userID, v.ID) {
			continue
		}
		if best == "" || v.ID < best {
			best = v.ID
		}
	}
	return best
}

// EnqueuePrompt 实现 RuntimeManager：立刻启动一轮 prompt（无持久化队列）；忙时等到上一轮退出。
// agentloop 本尊：投常驻 BotServe；Cursor / 快速模式：原 ExecutePrompt 路径。
func (m *Manager) EnqueuePrompt(ctx context.Context, req app.PromptEnqueueRequest) (string, error) {
	if m.life != nil {
		if err := m.life.AllowTurn(ctx, req.UserID, req.SessionID); err != nil {
			return "", err
		}
		switch strings.TrimSpace(req.Beat) {
		case "wake":
			if err := m.life.AllowWake(ctx, req.UserID, req.SessionID); err != nil {
				return "", err
			}
		case "dream":
			if err := m.life.AllowDream(ctx, req.UserID, req.SessionID); err != nil {
				return "", err
			}
			if err := m.stampDreamBaseline(ctx, req.UserID, req.SessionID); err != nil {
				return "", err
			}
		}
	}
	m.recordUserActivity(ctx, req)
	if m.botEternalEligible(ctx, req.UserID, req.SessionID) {
		return m.deliverBotServe(ctx, req)
	}
	return m.startPromptWhenIdle(ctx, PromptItem{
		UserID:      req.UserID,
		SessionID:   req.SessionID,
		ChannelType: req.ChannelType,
		EventID:     req.EventID,
		Text:        req.Text,
		RawPayload:  req.RawPayload,
		Meta:        req.Meta,
		Beat:        req.Beat,
	})
}

// stampDreamBaseline 把做梦长任务的角色写进会话基线。议程仍由插件唤醒词给出。
func (m *Manager) stampDreamBaseline(ctx context.Context, userID, sessionID string) error {
	if m == nil || m.store == nil {
		return nil
	}
	return m.store.UpsertSessionOverrideEnv(ctx, userID, sessionID, map[string]string{
		kernel.KeyPromptBaseline: bots.DreamBaseline,
	})
}

// HandleSessionMessage 处理通道控制消息。
// type=prompt（或缺省）：开口，空 Beat，忙时可 Steer。
// type=wake：唤醒，Beat=wake；忙则等闲再开。
// type=append：只追加本通道下次醒来词，不开轮。
// wakeTarget=worker 时带 workerId：平台保证这条长任务存在，wake 与 append 都直接入队到该会话。
func (m *Manager) HandleSessionMessage(ctx context.Context, sessionID, channel string, payload []byte) error {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return errors.New("sessionId is required")
	}
	if handled, err := m.handleControlMessage(ctx, sessionID, payload); handled || err != nil {
		return err
	}
	isPrompt := wsPayloadIsUserPrompt(payload)
	isWake := wsPayloadIsWake(payload)
	isAppend := wsPayloadIsAppend(payload)
	if !isPrompt && !isWake && !isAppend {
		return nil
	}
	session, ok := m.sessionInfo(sessionID)
	if !ok {
		return errors.New("session is not attached")
	}
	channel = strings.TrimSpace(channel)
	if channel == "" {
		channel = app.ChannelWeb
	}
	text := promptTextFromPayload(payload)
	target, err := m.pluginTurnTarget(ctx, session.UserID, sessionID, payload, isAppend || isWake)
	if err != nil {
		_ = m.pushEnvelope(sessionID, wsx.NewSnapshot(sessionID, session.UserID, "session.error", httpx.ErrorPayload(err.Error())))
		return err
	}
	if target.worker {
		sessionID = target.sessionID
		var ok bool
		session, ok = m.sessionInfo(sessionID)
		if !ok {
			return errors.New("session is not attached")
		}
	}
	if isAppend && !target.worker {
		if m.life == nil {
			return errors.New("assistant life unavailable")
		}
		if err := m.life.AppendWake(ctx, session.UserID, sessionID, channel, text); err != nil {
			_ = m.pushEnvelope(sessionID, wsx.NewSnapshot(sessionID, session.UserID, "session.error", httpx.ErrorPayload(err.Error())))
			return err
		}
		m.pushBotWakeChanged(ctx, session.UserID, sessionID)
		return nil
	}
	beat := target.beat
	if beat == "" {
		beat = wsIngressBeat(payload)
	}
	// 本尊常驻在回合里用冷启动留下的插件集投递。入队前再解析会挡在回显前面。
	if !m.botEternalEligible(ctx, session.UserID, sessionID) {
		_ = m.runLifecycle(ctx, session.UserID, sessionID, kernel.EventSessionUserMessage, map[string]any{"text": text}, false)
	}
	_, err = m.EnqueuePrompt(ctx, app.PromptEnqueueRequest{
		UserID:      session.UserID,
		SessionID:   sessionID,
		ChannelType: channel,
		Text:        text,
		Beat:        beat,
		RawPayload:  append([]byte(nil), payload...),
		Meta:        map[string]any{"raw_payload": string(payload)},
	})
	if err != nil {
		_ = m.pushEnvelope(sessionID, wsx.NewSnapshot(sessionID, session.UserID, "session.error", httpx.ErrorPayload(err.Error())))
		return err
	}
	return nil
}

// allowQueuedProgress 迟到的 queued 不能盖住已经出队后的阶段。
func (m *Manager) allowQueuedProgress(sessionID string) bool {
	_, current, _, _, _ := m.SessionTurnRuntimeSnapshot(sessionID)
	switch current {
	case "", "queued", queryProgressPhaseWaitingBackground:
		return true
	default:
		return false
	}
}

// pushQueryProgress 推真实 turn 阶段。phase 必须是当前正在做的事，禁止用 running 占位。
// detail 非空时写入 toolName，前端状态行优先显示该文案（例如「安装插件 foo」）。
func (m *Manager) pushQueryProgress(sessionID, userID, phase string, detail ...string) {
	sessionID = NormalizeSessionID(sessionID)
	phase = strings.TrimSpace(phase)
	if m == nil || sessionID == "" || phase == "" {
		return
	}
	if phase == "queued" && !m.allowQueuedProgress(sessionID) {
		return
	}
	data := map[string]any{"phase": phase}
	if len(detail) > 0 {
		if d := strings.TrimSpace(detail[0]); d != "" {
			data["toolName"] = d
		}
	}
	_ = m.pushEnvelope(sessionID, wsx.Envelope{
		ProtocolVersion: wsx.ProtocolVersion,
		EventID:         uuid.NewString(),
		SessionID:       sessionID,
		RunID:           "main",
		Seq:             m.nextSeq(sessionID),
		Timestamp:       time.Now().UTC(),
		OwnerUserID:     strings.TrimSpace(userID),
		Kind:            "delta",
		Type:            "turn.progress",
		Data:            data,
	})
}

// withTurnProgress 让 Ensure / 插件同步 / Cursor 安装把细节推到 loading_context。
func (m *Manager) withTurnProgress(ctx context.Context, sessionID, userID string) context.Context {
	sessionID = NormalizeSessionID(sessionID)
	userID = strings.TrimSpace(userID)
	if m == nil || sessionID == "" {
		return ctx
	}
	return desktop.WithProgress(ctx, func(detail string) {
		m.pushQueryProgress(sessionID, userID, "loading_context", detail)
	})
}

// queryProgressPhaseWaitingBackground 与 TS WS_PHASE_WAITING_BACKGROUND 对齐。
const queryProgressPhaseWaitingBackground = "waiting_background"

func (m *Manager) isWaitingBackgroundDrain(sessionID string) bool {
	_, phase, _, _, _ := m.SessionTurnRuntimeSnapshot(sessionID)
	return phase == queryProgressPhaseWaitingBackground
}

// preemptBackgroundDrain 发 session/cancel + 取消 CallStream，使 drain 经 isAborted 退出并释放 prompt 门闩。
func (m *Manager) preemptBackgroundDrain(sessionID string) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	be := m.backendForSession(sessionID)
	slog.Warn("preemptBackgroundDrain",
		"sessionId", sessionID,
		"reason", "new_prompt_while_waiting_background",
		"hasBackend", be != nil,
		"hasActivePrompt", m.hasActivePrompt(sessionID),
	)
	if be != nil {
		be.NotifyCancel()
	}
	m.cancelActivePrompt(sessionID, "preemptBackgroundDrain")
}

// ExecutePrompt 是浏览器和 channel 共用的 prompt bridge。
func (m *Manager) ExecutePrompt(ctx context.Context, job PromptJob, payload []byte) error {
	if m == nil || m.store == nil {
		return errors.New("store is not initialized")
	}
	sessionID := NormalizeSessionID(job.SessionID)
	if sessionID == "" {
		return nil
	}
	if strings.TrimSpace(job.UserID) == "" {
		return errors.New("userId is required")
	}
	startGen := m.currentUserStopGen(sessionID)
	// 先加载会话/runner，此时还没调模型；细节经 withTurnProgress 推到状态行。
	m.pushQueryProgress(sessionID, job.UserID, "loading_context", "加载会话")
	ctx = m.withTurnProgress(ctx, sessionID, job.UserID)
	if payload == nil {
		payload, _ = json.Marshal(map[string]any{"type": "prompt", "text": job.Text, "source": job.Source, "meta": job.Metadata})
	}
	attached, err := m.AttachSession(ctx, app.SessionAttachRequest{UserID: job.UserID, SessionID: sessionID, Mode: app.SessionAttachHeadless})
	if err != nil {
		return err
	}
	operDir, err := m.operWorkspaceDir(attached.UserID)
	if err != nil {
		return err
	}
	desktop.ReportProgress(ctx, "读取会话配置")
	sessionEnv, err := m.sessionOverrideEnv(ctx, attached.UserID, sessionID)
	if err != nil {
		return err
	}
	desktop.ReportProgress(ctx, "解析插件与模型")
	bundle, err := m.kernel.ResolveSession(ctx, attached.UserID, sessionID, sessionEnv)
	if err != nil {
		return err
	}
	if sessionEnv, err = m.runTurnStarted(ctx, attached.UserID, sessionID, bundle, sessionEnv); err != nil {
		return err
	}
	desktop.ReportProgress(ctx, "准备运行时")
	spec, err := m.kernel.BuildRuntimeSpec(ctx, bundle, withSessionPermissionDefaults(sessionEnv), m.platformEnv(attached.UserID, sessionID, bundle.Terminal.Workspace))
	if err != nil {
		return err
	}
	spec = m.prepareRuntimeSpec(ctx, attached.UserID, sessionID, spec)
	runtimeSnapshot, err := m.createRuntimeSnapshot(ctx, sessionID, attached.UserID, spec)
	if err != nil {
		return err
	}
	slog.Info("runtime spec", "sessionId", sessionID, "userId", attached.UserID, "protocol", spec.Model.Protocol, "model", spec.Model.Name)
	desktop.ReportProgress(ctx, "连接工作环境")
	be, err := m.openBackend(ctx, sessionID, attached.UserID, operDir, spec, runtimeSnapshot)
	if err != nil {
		return err
	}
	if be == nil {
		return errBackendNotReady
	}
	if err := be.RunPrompt(ctx, promptRun{
		Job:      job,
		UserID:   attached.UserID,
		OperDir:  operDir,
		Spec:     spec,
		Snapshot: runtimeSnapshot,
		Payload:  payload,
	}); err != nil {
		return err
	}
	if m.stoppedSince(sessionID, startGen) {
		return nil
	}
	_ = m.runLifecycle(ctx, attached.UserID, sessionID, kernel.EventTurnEnded, map[string]any{
		"channel":     job.Plan.ChannelType,
		"source":      job.Source,
		"beat":        jobBeat(job),
		"contextUsed": m.sessionContextUsed(sessionID),
	}, false)
	if sessionEnv, err := m.sessionOverrideEnv(ctx, attached.UserID, sessionID); err == nil && kernel.EnvFlag(sessionEnv, kernel.KeySessionKeepalive) {
		return nil
	}
	be.Close("exit_policy_after_turn")
	return nil
}

// handleControlMessage 处理浏览器控制消息，避免被当成用户 prompt 进入模型上下文。
func (m *Manager) handleControlMessage(ctx context.Context, sessionID string, payload []byte) (bool, error) {
	var msg map[string]any
	if err := json.Unmarshal(payload, &msg); err != nil {
		return false, nil
	}
	msgType := stringValue(msg["type"], "")
	switch msgType {
	case "abort", "permission.response":
	default:
		return false, nil
	}
	session, ok := m.sessionInfo(sessionID)
	if !ok {
		return true, errors.New("session is not attached")
	}
	be := m.backendForSession(sessionID)
	proto := ""
	alive := false
	if be != nil {
		proto = be.Protocol()
		alive = be.Alive()
	}
	slog.Warn("session control message",
		"sessionId", sessionID,
		"userId", session.UserID,
		"type", msgType,
		"backend", proto,
		"backendAlive", alive,
		"turnRunning", m.IsSessionTurnRunning(sessionID),
		"hasActivePrompt", m.hasActivePrompt(sessionID),
	)
	switch msgType {
	case "abort":
		m.stopSessionTurn(sessionID, session.UserID, "abort", "aborted by user")
		return true, nil
	case "permission.response":
		if be == nil || !be.Alive() {
			return true, errors.New("session backend 未就绪，无法应答 Build/权限")
		}
		if err := be.RespondPermission(msg); err != nil {
			return true, err
		}
		// Build 批准 CreatePlan：权威模式改为 agent，并记下待续跑。
		behavior := strings.TrimSpace(stringValue(msg["behavior"], ""))
		toolName := strings.TrimSpace(stringValue(msg["toolName"], ""))
		if behavior == "allow" && toolName == "CreatePlan" {
			m.rememberCursorUserMode(sessionID, "agent")
			m.markPendingPlanExecute(sessionID)
		}
		return true, nil
	default:
		return true, nil
	}
}

// stopSessionTurn 停止=硬杀收口：取消 turn、拆 CDP/权限死等、关后端、清 prompt 门闩。
func (m *Manager) stopSessionTurn(sessionID, userID, reason, queueError string) {
	if reason != "shutdown" {
		m.bumpUserStop(sessionID)
		m.dropPendingPlanExecute(sessionID)
	}
	m.cancelActivePrompt(sessionID, reason)
	if be := m.backendForSession(sessionID); be != nil {
		be.AbortHard()
		be.Close(reason)
	} else {
		agentlooptools.BrowserOnSessionDetach(sessionID)
	}
	m.clearPromptJobForSession(sessionID, queueError)
	m.clearTurnRuntime(sessionID)
	m.clearResumeAttempts(sessionID)
	if reason != "shutdown" {
		m.markSessionIdle(sessionID, "")
	}
	_ = m.pushEnvelope(sessionID, wsx.Envelope{
		ProtocolVersion: wsx.ProtocolVersion,
		EventID:         uuid.NewString(),
		SessionID:       sessionID,
		RunID:           "main",
		Seq:             m.nextSeq(sessionID),
		Timestamp:       time.Now().UTC(),
		OwnerUserID:     userID,
		Kind:            "delta",
		Type:            "turn.progress",
		Data:            map[string]any{"phase": "idle"},
	})
}

// IsSessionTurnRunning 判断会话当前是否确有 turn 在执行。
func (m *Manager) IsSessionTurnRunning(sessionID string) bool {
	running, _, _, _, _ := m.SessionTurnRuntimeSnapshot(sessionID)
	if running {
		return true
	}
	return m.sessionHasActivePromptJob(sessionID)
}

// SessionTurnRuntimeSnapshot 返回会话「当前 turn」的精确运行态快照。
// running 为真表示确有一个 turn 正在进行（非「进程存活」），attach 时据此如实还原前端顶栏与阶段计时。
func (m *Manager) SessionTurnRuntimeSnapshot(sessionID string) (running bool, phase, toolName, turnID string, startedAt time.Time) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return false, "", "", "", time.Time{}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	st, ok := m.sessionRuntime[sessionID]
	if !ok {
		return false, "", "", "", time.Time{}
	}
	return true, st.Phase, st.ToolName, st.TurnID, st.Updated
}

// trackTurnRuntime 在事件分发收口（pushEnvelope）维护每会话「当前 turn」精确运行态。
// 仅跟踪主 run（runId 为空或 "main"）。同一阶段保留 Updated，并把 startedAt 写进信封供前端计时。
func (m *Manager) trackTurnRuntime(sessionID string, envelope wsx.Envelope) {
	if envelope.RunID != "" && envelope.RunID != "main" {
		return
	}
	switch envelope.Type {
	case "turn.progress":
		data, _ := envelope.Data.(map[string]any)
		phase := strings.TrimSpace(stringValue(data["phase"], ""))
		// 空 / idle / aborting 均表示当前 turn 不再处于活跃执行态。
		if phase == "" || phase == "idle" || phase == "aborting" {
			m.clearTurnRuntime(sessionID)
			return
		}
		toolName := strings.TrimSpace(stringValue(data["toolName"], ""))
		now := time.Now().UTC()
		startedAt := now
		m.mu.Lock()
		if m.sessionRuntime == nil {
			m.sessionRuntime = make(map[string]sessionTurnRuntime)
		}
		if prev, ok := m.sessionRuntime[sessionID]; ok &&
			prev.Phase == phase &&
			prev.ToolName == toolName &&
			!prev.Updated.IsZero() {
			startedAt = prev.Updated
		}
		m.sessionRuntime[sessionID] = sessionTurnRuntime{
			Phase:    phase,
			ToolName: toolName,
			TurnID:   envelope.TurnID,
			Updated:  startedAt,
		}
		m.mu.Unlock()
		if data != nil {
			data["startedAt"] = startedAt.Format(time.RFC3339Nano)
		}
	case "turn.terminal", "session.error":
		m.clearTurnRuntime(sessionID)
	}
}

func (m *Manager) clearTurnRuntime(sessionID string) {
	m.mu.Lock()
	delete(m.sessionRuntime, sessionID)
	_, pendingMode := m.pendingSessionMode[sessionID]
	if pendingMode {
		delete(m.pendingSessionMode, sessionID)
	}
	_, pendingPlan := m.pendingPlanExecute[sessionID]
	if pendingPlan {
		delete(m.pendingPlanExecute, sessionID)
	}
	m.mu.Unlock()
	// mode 权威在 DB；flag 只表示 idle 后要再推一次给活进程。
	if pendingMode || pendingPlan {
		m.applySessionMode(context.Background(), sessionID, m.cursorUserModeOf(sessionID))
	}
	if pendingPlan {
		m.enqueuePlanExecuteContinue(sessionID)
	}
}

// markPendingSessionMode 标记 idle 后需按 DB 中的 WS_AGENT_MODE 补发 set_mode。
func (m *Manager) markPendingSessionMode(sessionID string) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" || m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pendingSessionMode == nil {
		m.pendingSessionMode = make(map[string]struct{})
	}
	m.pendingSessionMode[sessionID] = struct{}{}
}

// dropPendingPlanExecute 用户停止时丢掉待续跑的计划实现，本回合只收口。
func (m *Manager) dropPendingPlanExecute(sessionID string) {
	sessionID = NormalizeSessionID(sessionID)
	if m == nil || sessionID == "" {
		return
	}
	m.mu.Lock()
	delete(m.pendingPlanExecute, sessionID)
	m.mu.Unlock()
}

// markPendingPlanExecute 标记 Build 批准后需在 idle 续跑实现。
func (m *Manager) markPendingPlanExecute(sessionID string) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" || m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pendingPlanExecute == nil {
		m.pendingPlanExecute = make(map[string]struct{})
	}
	m.pendingPlanExecute[sessionID] = struct{}{}
}

// hasActivePrompt 判断会话是否仍有未返回的 CallStream（比 sessionRuntime 更贴近进程生命周期）。
func (m *Manager) hasActivePrompt(sessionID string) bool {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" || m == nil {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.promptCancels[sessionID] != nil
}

// enqueuePlanExecuteContinue 在 Build 批准的 turn 收口后补一句「按计划实现」，避免 plan 模式直接 end_turn。
func (m *Manager) enqueuePlanExecuteContinue(sessionID string) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" || m == nil {
		return
	}
	session, ok := m.sessionInfo(sessionID)
	if !ok {
		return
	}
	_, err := m.startPromptItem(context.Background(), PromptItem{
		UserID:      session.UserID,
		SessionID:   sessionID,
		ChannelType: m.sessionChannel(sessionID),
		Text:        "计划已批准。请立即按已批准计划开始编码实现，不要再进入 Plan 模式。",
		Meta: map[string]any{
			"ingress_source":    "plan_execute",
			"plan_execute":      true,
			"workspace_user_id": session.UserID,
		},
	})
	if err != nil {
		return
	}
}

// applySessionMode 向 Cursor 活进程非阻塞推送 session/set_mode；失败不阻断（下次握手再读 WS_AGENT_MODE）。
func (m *Manager) applySessionMode(ctx context.Context, sessionID, modeID string) {
	sessionID = NormalizeSessionID(sessionID)
	modeID = strings.TrimSpace(modeID)
	if sessionID == "" || modeID == "" {
		return
	}
	be := m.backendForSession(sessionID)
	if be == nil || !be.Alive() || be.Protocol() != backendProtocolCursor {
		return
	}
	_ = be.SetSessionMode(ctx, modeID)
}

// NotifyBrowserSessionMeta 向已附着会话的浏览器通道推一条 session.meta（不经 runner）。
func (m *Manager) NotifyBrowserSessionMeta(sessionID string, data map[string]any) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	session, ok := m.sessionInfo(sessionID)
	if !ok {
		return
	}
	payload := map[string]any{}
	for k, v := range data {
		payload[k] = v
	}
	_ = m.pushEnvelope(sessionID, wsx.NewSnapshot(sessionID, session.UserID, "session.snapshot", payload))
}

// BroadcastEnvChanged 向会话属主的全部浏览器连接广播 session.env.changed。
// changed 为会话环境视图（密钥为引用）本次变更的 key→新值（空串表示清空）；仅推在线浏览器，不落库。
// 会话可能尚未附着 runner、连接也可能未 listen（新建会话在底栏选字段），按属主投递保证底栏总能收到。
func (m *Manager) BroadcastEnvChanged(sessionID, userID string, changed map[string]string) {
	sessionID = NormalizeSessionID(sessionID)
	userID = strings.TrimSpace(userID)
	if sessionID == "" || userID == "" || len(changed) == 0 {
		return
	}
	envelope := wsx.NewRunnerEvent(sessionID, userID, "session.env.changed", map[string]any{"env": changed})
	_ = m.pushToConnections(m.userConnections(userID), envelope)
	m.kickBotRuntimeSync(userID, sessionID, botRuntimeNeedsFullSync(changed), changed)
}

// BroadcastUserEvent 向该用户全部通道连接推送用户级事件（不依赖 session listen）。
func (m *Manager) BroadcastUserEvent(userID, eventType string, data map[string]any) {
	userID = strings.TrimSpace(userID)
	eventType = strings.TrimSpace(eventType)
	if userID == "" || eventType == "" {
		return
	}
	if data == nil {
		data = map[string]any{}
	}
	envelope := wsx.NewRunnerEvent("", userID, eventType, data)
	_ = m.pushToConnections(m.userConnections(userID), envelope)
}

func (m *Manager) rememberChannel(sessionID, channel string) {
	sessionID = NormalizeSessionID(sessionID)
	channel = strings.TrimSpace(channel)
	if m == nil || sessionID == "" || channel == "" {
		return
	}
	m.mu.Lock()
	if m.lastPromptChannel == nil {
		m.lastPromptChannel = map[string]string{}
	}
	m.lastPromptChannel[sessionID] = channel
	m.mu.Unlock()
}

func (m *Manager) sessionChannel(sessionID string) string {
	sessionID = NormalizeSessionID(sessionID)
	if m == nil || sessionID == "" {
		return app.ChannelWeb
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if ch := strings.TrimSpace(m.lastPromptChannel[sessionID]); ch != "" {
		return ch
	}
	return app.ChannelWeb
}

// DetachSession 清除 session 附着上下文；切走只断 UI 附着，后台 turn 继续跑，不杀 runner。
// 通道推送按用户登记，本方法不注销 channelConns。
func (m *Manager) DetachSession(ctx context.Context, sessionID string) error {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return nil
	}
	_ = ctx
	app.RunSessionDetachHooks(sessionID)
	agentlooptools.BrowserOnSessionDetach(sessionID)
	m.mu.Lock()
	delete(m.sessions, sessionID)
	m.mu.Unlock()
	return nil
}

// SessionContext 实现 RuntimeManager：按 sessionId 返回项目上下文（userId/agent）。
func (m *Manager) SessionContext(sessionID string) (app.SessionAttachResult, bool) {
	return m.sessionInfo(NormalizeSessionID(sessionID))
}

// sessionInfo 返回已注册 session 的 agent 上下文。
func (m *Manager) sessionInfo(sessionID string) (app.SessionAttachResult, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if session, ok := m.sessions[sessionID]; ok {
		return session, true
	}
	return app.SessionAttachResult{}, false
}

// nextSeq 返回当前会话下一条 v3 envelope 序号，保持前端流式事件有序。
func (m *Manager) nextSeq(sessionID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	seq := m.seq[sessionID] + 1
	m.seq[sessionID] = seq
	return seq
}

// operWorkspaceDir 返回用户工作区根：{agentsRoot}/users/{userId}。
// 对应虚拟机 /home/autoai；CWD 子目录（如 git clone 仓名）落在这棵树下。
func (m *Manager) operWorkspaceDir(userID string) (string, error) {
	workspaceUserID, err := app.NormalizeWorkspaceUserID(userID)
	if err != nil {
		return "", err
	}
	return filepath.Join(m.config.AgentsRoot, "users", workspaceUserID), nil
}

// sessionOverrideEnv 读取 DB 中的 session 级 env 覆盖。
func (m *Manager) sessionOverrideEnv(ctx context.Context, ownerUserID string, sessionID string) (map[string]string, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" {
		return nil, errors.New("session override env requires owner user id")
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return nil, errors.New("session override env requires session id")
	}
	return m.store.GetSessionOverrideEnv(ctx, ownerUserID, sessionID)
}

// prepareRuntimeSpec 并入助手自写技能。名下长任务去掉通道/唤醒插件的技能与目录。
func (m *Manager) prepareRuntimeSpec(ctx context.Context, userID, sessionID string, spec kernel.RuntimeSpec) kernel.RuntimeSpec {
	spec = m.enrichSpecWorkspaceSkills(ctx, userID, spec)
	if m.sessionIsLongTask(userID, sessionID) {
		spec = kernel.OmitChannelTools(spec)
	}
	return spec
}

// enrichSpecWorkspaceSkills 把该助手 .autoai/bots/{botId}/skills 下用户写入的技能并入 RuntimeSpec。
func (m *Manager) enrichSpecWorkspaceSkills(ctx context.Context, userID string, spec kernel.RuntimeSpec) kernel.RuntimeSpec {
	if m == nil || m.desktop == nil {
		return spec
	}
	botID := kernel.BotIDFromMemoryPath(spec.Env[kernel.KeyMemory])
	skillsRoot := kernel.BotSkillsRel(botID)
	if skillsRoot == "" {
		return spec
	}
	target, err := desktop.ResolveWorkspaceDevice(spec.Env)
	if err != nil {
		return spec
	}
	desk, err := m.EnsureWorkspace(ctx, userID, target.Ref)
	if err != nil {
		slog.Debug("workspace skills", "userId", userID, "err", err)
		return spec
	}
	deviceID := desk.DeviceID()
	defer m.ReleaseWorkspace(userID, deviceID)
	discovered := kernel.DiscoverWorkspaceSkills(ctx, desk, spec.Bundle.Terminal.Workspace, skillsRoot)
	if len(discovered) == 0 {
		return spec
	}
	had := make(map[string]struct{}, len(spec.Skills))
	for _, sk := range spec.Skills {
		had[sk.Name] = struct{}{}
	}
	spec.Skills = kernel.AppendWorkspaceSkills(spec.Skills, spec.Bundle.Terminal.Workspace, skillsRoot, discovered)
	if spec.Env == nil {
		spec.Env = map[string]string{}
	}
	for _, sk := range spec.Skills {
		if _, ok := had[sk.Name]; ok {
			continue
		}
		spec.Env[kernel.SkillDirEnvPrefix+kernel.EnvName(sk.Name)] = sk.Path
	}
	return spec
}

func (m *Manager) createRuntimeSnapshot(ctx context.Context, sessionID, userID string, spec kernel.RuntimeSpec) (runner.RuntimeConfigSnapshot, error) {
	history := store.NewSessionHistory(m.store)
	rc, err := history.LoadRuntimeContext(ctx, userID, sessionID)
	if err != nil {
		return runner.RuntimeConfigSnapshot{}, err
	}
	// 业务语义：消息上的 usage 常因流式就地回填未再发 message_updated 而缺失；
	// 冷启动必须以 turn.terminal / session.meta 的累计 sessionUsage 为准。
	var sessionUsage map[string]any
	if usage, usageErr := sessionsvc.ResolveSessionUsage(ctx, history, userID, sessionID); usageErr == nil {
		sessionUsage = usage
	}
	// 展示下标与库内最大 completed 对齐：agentloop↔cursor 切换或压缩后消息变短时，
	// 不能只按 len(Messages) 续写，否则会撞旧槽、岗位轨墙钟冻在过去。
	next := rc.NextIndex
	if max, maxErr := m.store.MaxMainSessionDeltaIndex(ctx, sessionID); maxErr == nil && max+1 > next {
		next = max + 1
	}
	return runner.RuntimeConfigSnapshot{
		Spec:         spec,
		Messages:     rc.Messages,
		NextIndex:    next,
		SessionUsage: sessionUsage,
	}, nil
}

// registerPromptCancel 登记当前会话 CallStream 的取消函数，供 abort 控制面立刻打断。
func (m *Manager) registerPromptCancel(sessionID string, cancel context.CancelFunc) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" || cancel == nil {
		return
	}
	m.mu.Lock()
	m.promptCancels[sessionID] = cancel
	delete(m.askEndedTurn, sessionID)
	m.mu.Unlock()
	m.kickSteerPump(sessionID)
}

// unregisterPromptCancel 在 CallStream 结束后移除取消登记，避免误伤下一轮 prompt。
func (m *Manager) unregisterPromptCancel(sessionID string) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.promptCancels, sessionID)
}

// cancelActivePrompt 取消当前会话正在进行的 CallStream。
// TS / 超时路径可能 Kill；Cursor ACP 在 CallStream 内软等待 cancel 收口，默认不杀进程。
func (m *Manager) cancelActivePrompt(sessionID string, reason string) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	m.mu.Lock()
	cancel := m.promptCancels[sessionID]
	m.mu.Unlock()
	be := m.backendForSession(sessionID)
	proto := ""
	if be != nil {
		proto = be.Protocol()
	}
	slog.Warn("cancelActivePrompt",
		"sessionId", sessionID,
		"reason", reason,
		"hadCancel", cancel != nil,
		"backend", proto,
		"via", callerFunc(1),
	)
	if cancel != nil {
		cancel()
	}
}
