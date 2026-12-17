package desktop

import "strings"

// 会话 env：当前工作空间终端 id（Host 左栏「终端」绑定写入）。
const EnvWorkspaceDevice = "WS_WORKSPACE_DEVICE"

// Target 一次 Ensure / PTY / 画面所指向的工作空间设备。
type Target struct {
	Ref string // deviceId（rt-*）
}

// ResolveWorkspaceDevice 从会话 env 解析工作空间设备；缺键或空串直接失败。
func ResolveWorkspaceDevice(env map[string]string) (Target, error) {
	ref := strings.TrimSpace(envGet(env, EnvWorkspaceDevice))
	if ref == "" {
		return Target{}, errNoWorkspaceDevice
	}
	return Target{Ref: ref}, nil
}

// ParseDeviceID 校验并包装设备 id；空串失败。
func ParseDeviceID(deviceID string) (Target, error) {
	ref := strings.TrimSpace(deviceID)
	if ref == "" {
		return Target{}, errNoWorkspaceDevice
	}
	return Target{Ref: ref}, nil
}

// Key 用作 Manager 缓存键后缀。
func (t Target) Key() string {
	return strings.TrimSpace(t.Ref)
}

// IsClient 是否指向一台设备（非空 id）。
func (t Target) IsClient() bool {
	return strings.TrimSpace(t.Ref) != ""
}

func envGet(env map[string]string, key string) string {
	if env == nil {
		return ""
	}
	return env[key]
}

// RuntimeKey 用户 + 目标 → Manager 缓存键。
func RuntimeKey(userID string, t Target) string {
	return strings.TrimSpace(userID) + "\x00" + t.Key()
}
