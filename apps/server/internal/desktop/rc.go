package desktop

import (
	"strings"
)

// RCProtocol 远控协议版本；设备登记 capabilities 含此值才可远控。
const RCProtocol = "rc2"

// HasCapability 能力列表是否包含 name（不区分大小写）。
func HasCapability(caps []string, name string) bool {
	for _, c := range caps {
		if strings.EqualFold(strings.TrimSpace(c), name) {
			return true
		}
	}
	return false
}

// rcUnavailableMessage 无 rc2 时的人话。
func rcUnavailableMessage(osName string) string {
	switch strings.ToLower(strings.TrimSpace(osName)) {
	case "linux":
		return "该工作环境无可用桌面，不支持远控"
	case "android":
		return "该 Android 设备尚未具备画面远控"
	default:
		return "该设备的 runtime 版本过旧，不支持远控，请升级到最新版本"
	}
}
