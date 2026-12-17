package channel

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"autoai/agent/internal/common/sessionenv"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/runner"
)

// ensureCursorBackend 复用或拉起 Cursor ACP 后端；同步工作区与启动子进程在锁外。
func (m *Manager) ensureCursorBackend(
	ctx context.Context,
	sessionID string,
	userID string,
	spec kernel.RuntimeSpec,
) (*cursorACPBackend, error) {
	envFingerprint, err := store.FingerprintJSON(map[string]any{"env": spec.Env, "model": spec.Model})
	if err != nil {
		return nil, err
	}

	now := time.Now()
	if cur := m.cursorBackend(sessionID); cur != nil {
		if cursorBackendReusable(cur, envFingerprint, now) {
			return cur, nil
		}
		oldAlive := cur.Alive()
		reason := "kind_or_env_mismatch_or_dead"
		if oldAlive && cur.envFingerprint == envFingerprint {
			reason = "cursor_auth_renew"
		}
		m.closeRunner(sessionID, reason)
		slog.Warn("ensureCursorBackend replacing",
			"sessionId", sessionID,
			"userId", userID,
			"oldAlive", oldAlive,
			"reason", reason,
			"authExpiresAt", cur.authExpiresAt,
			"via", callerFunc(1),
		)
	}

	proc, authExpiresAt, err := m.startRunnerProcess(ctx, sessionID, userID, spec)
	if err != nil {
		slog.Warn("ensureCursorBackend start failed",
			"sessionId", sessionID,
			"userId", userID,
			"err", err,
		)
		return nil, err
	}

	proc.SetLogContext(sessionID, userID, m.config.AgentsRoot)
	sid, uid := sessionID, userID
	proc.SetOnExit(func(exitErr error) {
		msg := "session runner 已异常退出"
		if exitErr != nil && strings.TrimSpace(exitErr.Error()) != "" {
			msg = exitErr.Error()
		}
		slog.Warn("runner OnExit unexpected",
			"sessionId", sid,
			"userId", uid,
			"err", msg,
		)
		m.notifyUnexpectedRunnerExit(sid, uid, msg)
		m.clearPromptJobForSession(sid, msg)
	})

	if race := m.cursorBackend(sessionID); cursorBackendReusable(race, envFingerprint, time.Now()) {
		slog.Warn("ensureCursorBackend discard duplicate start",
			"sessionId", sessionID,
			"userId", userID,
			"reason", "race_existing_alive",
		)
		_ = proc.Close()
		return race, nil
	}
	if stale := m.cursorBackend(sessionID); stale != nil {
		m.closeRunner(sessionID, "race_stale")
	}
	be := &cursorACPBackend{
		m:              m,
		sessionID:      sessionID,
		proc:           proc,
		envFingerprint: envFingerprint,
		authExpiresAt:  authExpiresAt,
	}
	m.putBackend(sessionID, be)
	slog.Info("ensureCursorBackend started",
		"sessionId", sessionID,
		"userId", userID,
		"authExpiresAt", authExpiresAt,
	)
	return be, nil
}

// cursorBackendReusable 进程仍活、运行时指纹未变、accessToken 距过期仍有余量，则复用。
func cursorBackendReusable(cur *cursorACPBackend, envFingerprint string, now time.Time) bool {
	return cur != nil && cur.Alive() && cur.envFingerprint == envFingerprint && runner.CursorAuthFresh(cur.authExpiresAt, now)
}

// startRunnerProcess 在无 Manager 锁的情况下同步工作区并拉起 Cursor ACP 子进程。
// 工作空间可为 Linux 工作环境或任意已上线的本机/SSH 终端（经该终端的 autoai-runtime 起 cursor-agent）。
func (m *Manager) startRunnerProcess(ctx context.Context, sessionID, userID string, spec kernel.RuntimeSpec) (runner.Backend, time.Time, error) {
	env := spec.Env
	target, err := desktop.ResolveWorkspaceDevice(env)
	if err != nil {
		return nil, time.Time{}, err
	}
	if m.desktop == nil {
		return nil, time.Time{}, errors.New("runtime manager is required")
	}
	// CWD 环境是相对工作区根的单段名；Desk 契约即相对路径，设备绝对路径只在 ACP 侧拼 WorkspaceRoot。
	cwdRel, err := desktop.NormalizeWorkspaceRel(sessionenv.WorkDir(env))
	if err != nil {
		return nil, time.Time{}, errors.New("invalid session CWD: " + sessionenv.WorkDir(env))
	}

	desktop.ReportProgress(ctx, "就绪工作环境")
	desk, err := m.EnsureWorkspace(ctx, userID, target.Ref)
	if err != nil {
		return nil, time.Time{}, err
	}
	deviceID := desk.DeviceID()
	released := false
	release := func() {
		if !released {
			released = true
			m.unbindHostExec(sessionID, desk)
			m.ReleaseWorkspace(userID, deviceID)
		}
	}
	if err := desk.Mkdir(ctx, cwdRel); err != nil {
		release()
		return nil, time.Time{}, err
	}
	m.bindHostExec(sessionID, hostExecTarget{desk: desk, cwd: cwdRel, env: env})
	desktop.ReportProgress(ctx, "启动 Cursor 代理")
	started, authExpiresAt, err := m.startCursorOnWorkspace(ctx, sessionID, spec, cwdRel, desk, release)
	if err != nil {
		release()
		return nil, time.Time{}, err
	}
	return started, authExpiresAt, nil
}

// startCursorOnWorkspace 在当前会话工作空间（Linux 工作环境或本机/SSH 终端）内启动 `cursor-agent acp`：
//  1. 进程环境取运行时输入的 Env（插件路径与平台地址换成终端内可达值），模型凭据只进 auth.json；
//  2. 在会话目录写好技能；MCP（平台 autoai-host 与插件 MCP）经 ACP session/new|load|resume 交付；
//  3. 用服务商 User API Key 换 token，经 Desktop.PrepareCursorAuth 交给目标 runtime 落盘并拿回进程环境；
//  4. 经运行时在会话目录起管道进程，stdin/stdout 即 ACP 通道；
//  5. 进程退出后释放工作空间引用；运行时与网关断连时目标侧自动结束该进程。
func (m *Manager) startCursorOnWorkspace(
	ctx context.Context,
	sessionID string,
	spec kernel.RuntimeSpec,
	cwdRel string,
	desk desktop.Desktop,
	release func(),
) (runner.Backend, time.Time, error) {
	sessionID = NormalizeSessionID(sessionID)
	if err := desk.Mkdir(ctx, cwdRel); err != nil {
		return nil, time.Time{}, err
	}
	desktop.ReportProgress(ctx, "检查 Cursor CLI")
	agentBin, err := resolveCursorAgentBin(ctx, desk)
	if err != nil {
		return nil, time.Time{}, err
	}
	launch, err := cursorLaunchOfHost(m.linuxHost, m.desktop, desk.UserID(), spec, desk, cwdRel)
	if err != nil {
		return nil, time.Time{}, err
	}
	cursorEnv := launch.Env
	if cursorEnv == nil {
		cursorEnv = map[string]string{}
	}
	if sessionID != "" {
		// 同会话旧 ACP 先按标记杀掉，再起新进程（每轮关闭后若 Kill 不彻底，靠这里收尸）。
		if err := desk.KillTagged(desktop.CursorACPSessionEnvKey, sessionID); err != nil {
			slog.Warn("cursor acp pre-start kill tagged", "sessionId", sessionID, "err", err)
		}
		cursorEnv[desktop.CursorACPSessionEnvKey] = sessionID
	}
	desktop.ReportProgress(ctx, "同步 Cursor 技能")
	if err := SyncCursorSkills(ctx, launch.Skills); err != nil {
		return nil, time.Time{}, err
	}
	desktop.ReportProgress(ctx, "同步 Cursor 记忆规则")
	rulesFingerprint, err := m.syncCursorMemoryRulesForSession(ctx, desk.UserID(), sessionID, cwdRel, desk)
	if err != nil {
		return nil, time.Time{}, err
	}
	if err := excludeCursorDirFromGit(ctx, desk, cwdRel); err != nil {
		slog.Warn("cursor exclude .cursor from git", "cwd", cwdRel, "err", err)
	}

	authJSON, err := runner.CursorAuthJSON(ctx, "", launch.APIKey, launch.AuthToken)
	if err != nil {
		return nil, time.Time{}, err
	}
	authExpiresAt := runner.CursorAuthExpiry(authJSON, time.Now())
	authEnv, err := desk.PrepareCursorAuth(ctx, authJSON)
	if err != nil {
		return nil, time.Time{}, err
	}
	for k, v := range authEnv {
		cursorEnv[k] = v
	}
	// ACP session/new 的 cwd 须是执行目标上的绝对路径（由设备上报的 WorkspaceRoot 拼接）。
	targetCwd := desktop.WorkspacePath(desk.WorkspaceRoot(), cwdRel)
	// --approve-mcps：ACP 已连上的 MCP 须批准后模型才能 call；否则只见 tools/list。
	proc, err := desk.StartProc(ctx, desktop.ProcReq{
		Argv: []string{agentBin, "--approve-mcps", "acp"},
		Cwd:  cwdRel,
		Env:  cursorEnv,
	})
	if err != nil {
		return nil, time.Time{}, err
	}
	started, err := runner.StartCursorACP(ctx, runner.CursorACPOptions{
		Proc:             proc,
		Cwd:              targetCwd,
		MCP:              launch.MCP,
		Model:            launch.Model,
		Mode:             strings.TrimSpace(cursorEnv["WS_AGENT_MODE"]),
		RulesFingerprint: rulesFingerprint,
		WriteFile:        desk.Write,
		OnExit:           release,
	})
	if err != nil {
		return nil, time.Time{}, err
	}
	return started, authExpiresAt, nil
}

// killCursorACPTagged 按 AUTOAI_ACP_SESSION 清扫本会话残留 cursor-agent（Close/Kill 不彻底时补刀）。
func (m *Manager) killCursorACPTagged(sessionID string, host hostExecTarget) {
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" || host.desk == nil {
		return
	}
	if err := host.desk.KillTagged(desktop.CursorACPSessionEnvKey, sessionID); err != nil {
		slog.Warn("cursor acp kill tagged", "sessionId", sessionID, "err", err)
	}
}
