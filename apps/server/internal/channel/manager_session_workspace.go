package channel

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"autoai/agent/internal/desktop"
	"autoai/agent/internal/linuxhost"
)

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
