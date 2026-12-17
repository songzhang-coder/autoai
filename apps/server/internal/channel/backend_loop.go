package channel

import (
	"context"
	"errors"
	"log/slog"

	"autoai/agent/internal/agentloop"
	"autoai/agent/internal/common/sessionenv"
	"autoai/agent/internal/common/wsx"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/runner"
)

func loopPermissionData(data map[string]any) map[string]any {
	if data == nil {
		return map[string]any{}
	}
	return map[string]any{
		"requestId":  data["requestId"],
		"title":      data["toolName"],
		"toolCallId": data["toolUseId"],
		"message":    data["description"],
		"input":      data["input"],
	}
}

// ensureLoopBackend 复用或打开 AgentLoop 后端。
func (m *Manager) ensureLoopBackend(
	ctx context.Context,
	sessionID, userID string,
	operDir string,
	snapshot runner.RuntimeConfigSnapshot,
) (*agentLoopBackend, error) {
	env := snapshot.Spec.Env
	target, err := desktop.ResolveWorkspaceDevice(env)
	if err != nil {
		return nil, err
	}
	if cur := m.loopBackend(sessionID); cur != nil {
		if cur.Alive() && cur.deviceID == target.Ref {
			if err := cur.sess.ApplyRuntimeSnapshot(ctx, snapshot); err != nil {
				return nil, err
			}
			return cur, nil
		}
		m.closeRunner(sessionID, "device_or_dead")
	}

	cwdName := sessionenv.WorkDir(env)
	cwd, cwdOK := sessionenv.ResolveCWD(cwdName, operDir)
	if !cwdOK {
		cwd = operDir
	}
	if m.desktop == nil {
		return nil, errors.New("runtime manager is required")
	}
	desktop.ReportProgress(ctx, "就绪工作环境")
	desk, err := m.EnsureWorkspace(ctx, userID, target.Ref)
	if err != nil {
		return nil, err
	}
	deviceID := desk.DeviceID()
	guestCWD, cwdErr := desktop.GuestCWDForDesktop(desk, cwd)
	if cwdErr != nil {
		m.ReleaseWorkspace(userID, deviceID)
		return nil, cwdErr
	}
	if err := desk.Mkdir(ctx, guestCWD); err != nil {
		m.ReleaseWorkspace(userID, deviceID)
		return nil, err
	}
	titleSettled, err := m.store.SessionTitleSettled(ctx, sessionID)
	if err != nil {
		slog.Warn("session title settled", "sessionId", sessionID, "err", err)
	}
	sess, err := agentloop.Open(ctx, agentloop.OpenOptions{
		SessionID:    sessionID,
		TitleSettled: titleSettled,
		UserID:       userID,
		OperDir:      operDir,
		CWD:          guestCWD,
		Snapshot:     snapshot,
		Desktop:      desk,
		PluginAction: m.runPluginAction,
		DesktopOps:   m.desktopOps(),
		SchedulerBot: m.sessionIsAssistant(userID, sessionID),
		StartLive: func(ctx context.Context, text string) error {
			return m.startBoundLive(ctx, userID, sessionID, text)
		},
		OnAiTitle: func(sid, title, source string) {
			written, err := m.store.SetSessionAiTitle(context.Background(), sid, title, source)
			if err != nil {
				slog.Warn("ai title write", "sessionId", sid, "err", err)
				return
			}
			if !written {
				return
			}
			slog.Info("ai title written", "sessionId", sid, "source", source, "runes", len([]rune(title)))
			if err := m.pushEnvelope(sid, wsx.NewSnapshot(sid, userID, "session.snapshot", map[string]any{
				"sessionId": sid,
				"aiTitle":   title,
			})); err != nil {
				slog.Warn("ai title push", "sessionId", sid, "err", err)
			}
		},
	})
	if err != nil {
		m.ReleaseWorkspace(userID, deviceID)
		return nil, err
	}
	sess.SetCompactPolicy(m.compactPolicy(ctx, userID, sessionID))
	if race := m.loopBackend(sessionID); race != nil && race.Alive() {
		sess.Close()
		m.ReleaseWorkspace(userID, deviceID)
		return race, nil
	}
	be := &agentLoopBackend{m: m, sessionID: sessionID, sess: sess, deviceID: deviceID}
	m.putBackend(sessionID, be)
	return be, nil
}
