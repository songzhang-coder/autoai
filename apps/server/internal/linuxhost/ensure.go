package linuxhost

import (
	"context"
	"fmt"
	"strings"

	"autoai/agent/internal/desktop"
)

func wakeOwned(ctx context.Context, host *Host, userID, deviceID string) (string, error) {
	userID = strings.TrimSpace(userID)
	deviceID = strings.TrimSpace(deviceID)
	if host == nil {
		return deviceID, nil
	}
	deviceID = host.MigrateDeviceID(userID, deviceID)
	live, handled, err := host.EnsureIfOwned(ctx, userID, deviceID)
	if handled {
		if err != nil {
			return "", err
		}
		return live, nil
	}
	return deviceID, nil
}

// rematerializeUbuntu 绑定设备缺失或不可用时拉起/复用 Ubuntu 云桌面。
func rematerializeUbuntu(ctx context.Context, host *Host, userID string) (string, error) {
	if host == nil {
		return "", fmt.Errorf("linux host unavailable")
	}
	return host.EnsureDevice(ctx, userID, desktop.PlatformFlavorUbuntu)
}

// resolveWorkspaceDevice 解析可用工作环境：记录还在则唤醒；缺失/回收/下架品类则新建 Ubuntu。
func resolveWorkspaceDevice(ctx context.Context, host *Host, desk *desktop.Manager, userID, deviceID string) (string, error) {
	userID = strings.TrimSpace(userID)
	deviceID = strings.TrimSpace(deviceID)
	if host != nil {
		deviceID = host.MigrateDeviceID(userID, deviceID)
	}
	if desk != nil && deviceID != "" && desk.HasTerminalRecord(userID, deviceID) {
		if host == nil || !host.Owns(userID, deviceID) {
			return deviceID, nil
		}
		live, err := wakeOwned(ctx, host, userID, deviceID)
		if err == nil && strings.TrimSpace(live) != "" {
			return live, nil
		}
	}
	if host == nil {
		id, err := wakeOwned(ctx, host, userID, deviceID)
		if err != nil {
			return "", err
		}
		return id, nil
	}
	return rematerializeUbuntu(ctx, host, userID)
}

// EnsureDevice 拉起宿主拥有的容器（如有），再取得在线句柄；不做工作区插件供给。
func EnsureDevice(ctx context.Context, host *Host, desk *desktop.Manager, userID, deviceID string) (desktop.Desktop, error) {
	if desk == nil {
		return nil, fmt.Errorf("desktop manager is required")
	}
	id, err := resolveWorkspaceDevice(ctx, host, desk, userID, deviceID)
	if err != nil {
		return nil, err
	}
	return desk.Ensure(ctx, userID, id)
}

// EnsureWorkspace 装配入口：宿主拥有的设备先拉起容器，再就绪工作区并完成插件供给。
// 绑定终端已删除或回收时，默认新建/复用 Ubuntu 云桌面。
func EnsureWorkspace(ctx context.Context, host *Host, desk *desktop.Manager, userID, deviceID string) (desktop.Desktop, error) {
	if desk == nil {
		return nil, fmt.Errorf("desktop manager is required")
	}
	id, err := resolveWorkspaceDevice(ctx, host, desk, userID, deviceID)
	if err != nil {
		return nil, err
	}
	return desk.ReadyWorkspace(ctx, userID, id)
}

// ReleaseWorkspace 释放工作环境引用；若为宿主设备则同步减宿主引用。
func ReleaseWorkspace(host *Host, desk *desktop.Manager, userID, deviceID string) {
	userID = strings.TrimSpace(userID)
	deviceID = strings.TrimSpace(deviceID)
	if desk != nil {
		desk.Release(userID, deviceID)
	}
	if host != nil && host.Owns(userID, deviceID) {
		host.Release(userID)
	}
}

// PrepareGuestEnv 复制会话 env 供终端进程使用；AUTOAI_HTTP_ORIGIN 保持配置原值（安装写入、直读）。
func PrepareGuestEnv(host *Host, desk *desktop.Manager, userID string, d desktop.Desktop, env map[string]string) (map[string]string, error) {
	_ = host
	_ = desk
	_ = userID
	return desktop.GuestRuntimeEnv(env, d)
}
