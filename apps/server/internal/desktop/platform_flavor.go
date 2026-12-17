package desktop

import "strings"

// 平台云桌面品类。当前上架仅 Ubuntu；kylin 常量保留给存量终端展示与解绑。
const (
	PlatformFlavorUbuntu = "ubuntu"
	PlatformFlavorKylin  = "kylin"
)

// NormalizePlatformFlavor 归一化品类；空串视为 ubuntu（旧平台票）。
func NormalizePlatformFlavor(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case PlatformFlavorKylin:
		return PlatformFlavorKylin
	case PlatformFlavorUbuntu, "":
		return PlatformFlavorUbuntu
	default:
		return PlatformFlavorUbuntu
	}
}

// ValidPlatformFlavor 请求体是否为当前可新建的品类。
func ValidPlatformFlavor(raw string) bool {
	return strings.ToLower(strings.TrimSpace(raw)) == PlatformFlavorUbuntu
}

// PlatformFlavorLabel 终端默认展示名。
func PlatformFlavorLabel(flavor string) string {
	switch NormalizePlatformFlavor(flavor) {
	case PlatformFlavorKylin:
		return "麒麟云桌面"
	default:
		return "Ubuntu 云桌面"
	}
}
