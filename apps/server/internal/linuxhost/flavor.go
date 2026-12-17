package linuxhost

import (
	"path/filepath"
	"strings"

	"autoai/agent/internal/desktop"
)

const (
	imageUbuntu = "autoai/user-desktop:latest"
	imageKylin  = "autoai/kylin-desktop:latest"
)

func normalizeFlavor(raw string) string {
	return desktop.NormalizePlatformFlavor(raw)
}

func imageForFlavor(flavor string) string {
	switch normalizeFlavor(flavor) {
	case desktop.PlatformFlavorKylin:
		return imageKylin
	default:
		return imageUbuntu
	}
}

func containerNameFor(userID, flavor string) string {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return '-'
		}
	}, userID)
	if safe == "" {
		safe = "user"
	}
	flavor = normalizeFlavor(flavor)
	return "autoai-desk-" + flavor + "-" + safe
}

// legacyContainerName 品类拆分前的容器名；Ensure/Destroy 时拆除，不再复用。
func legacyContainerName(userID string) string {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return '-'
		}
	}, userID)
	if safe == "" {
		safe = "user"
	}
	return "autoai-desk-" + safe
}

// workspaceDir 云桌面家目录：users/{uid}/desk-{flavor} → 容器 /home/autoai。
func workspaceDir(userDir, flavor string) string {
	return filepath.Join(userDir, "desk-"+normalizeFlavor(flavor))
}

func hostStateFileName(flavor string) string {
	return "linuxhost-" + normalizeFlavor(flavor) + ".json"
}
