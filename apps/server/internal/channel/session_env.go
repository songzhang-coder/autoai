package channel

const (
	wsPermissionModeKey = "WS_PERMISSION_MODE"
	wsDefaultPermMode   = "default"
)

// withSessionPermissionDefaults 会话权限固定为 default（已移除 plan 模式）。
func withSessionPermissionDefaults(sessionEnv map[string]string) map[string]string {
	out := mergeStringMaps(sessionEnv, nil)
	out[wsPermissionModeKey] = wsDefaultPermMode
	return out
}
