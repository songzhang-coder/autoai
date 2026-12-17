package linuxhost

import (
	"os"
	"path/filepath"
	"strings"

	"autoai/agent/internal/desktop"
)

// workerHomesRoot Worker 本机家目录根；空则网关 Local 仍用 agentsRoot/users。
func workerHomesRoot() string {
	if v := strings.TrimSpace(os.Getenv("AUTOAI_DESK_HOMES_ROOT")); v != "" {
		return filepath.Clean(v)
	}
	return "/var/lib/autoai/users"
}

// resolveWorkDir 计算某用户品类桌面家目录路径。
// local：agentsRoot/users/{uid}/desk-{flavor}
// remote：AUTOAI_DESK_HOMES_ROOT/{uid}/desk-{flavor}（Worker 侧）
func resolveWorkDir(agentsRoot, userID, flavor string, remote bool) (string, error) {
	flavor = normalizeFlavor(flavor)
	if remote {
		return filepath.Join(workerHomesRoot(), userID, "desk-"+flavor), nil
	}
	userDir, err := desktop.UserDir(agentsRoot, userID)
	if err != nil {
		return "", err
	}
	return workspaceDir(userDir, flavor), nil
}

// userDirForLocal 本机 UserDir（desk 父目录）。
func userDirForLocal(agentsRoot, userID string) (string, error) {
	return desktop.UserDir(agentsRoot, userID)
}
