// Package procenv 为子进程补齐基础环境变量。
//
// 背景：autoai 以 systemd 系统服务运行（unit 里没有 User=），进程环境只有最小集合：
// 没有 HOME/USER/LOGNAME。Cursor CLI 的启动脚本用 `set -u` 读 $HOME（缺了直接 exit 1），
// Go 工具链缺 HOME 时找不到模块缓存（go: module cache not found），npm/git 也会受影响。
// 这里统一补齐，并且 HOME 优先取会话用户的 home。
package procenv

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

// DefaultPath 是补给孩子进程的 PATH：systemd 只给最小环境，外部工具常依赖常规路径。
const DefaultPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// Ensure 返回补齐 HOME/USER/LOGNAME/PATH 之后的环境变量数组。
// 已存在的键一律保留，不覆盖调用方显式传入的值。
func Ensure(environ []string, userID string) []string {
	have := map[string]bool{}
	for _, kv := range environ {
		key, _, ok := strings.Cut(kv, "=")
		if !ok || strings.TrimSpace(key) == "" {
			continue
		}
		have[key] = true
	}
	setIfMissing := func(key, value string) {
		if value == "" || have[key] {
			return
		}
		environ = append(environ, key+"="+value)
		have[key] = true
	}

	userID = strings.TrimSpace(userID)
	setIfMissing("HOME", UserHome(userID))
	if userID != "" && !strings.Contains(userID, "/") {
		setIfMissing("USER", userID)
		setIfMissing("LOGNAME", userID)
	}
	setIfMissing("PATH", DefaultPath)
	return environ
}

// UserHome 解析会话用户的 home：先查 passwd，再回退 /home/<user>，最后用服务账户 HOME。
func UserHome(userID string) string {
	userID = strings.TrimSpace(userID)
	if userID != "" && !strings.Contains(userID, "/") {
		if rec, err := user.Lookup(userID); err == nil && strings.TrimSpace(rec.HomeDir) != "" {
			return strings.TrimSpace(rec.HomeDir)
		}
		guess := filepath.Join("/home", userID)
		if st, err := os.Stat(guess); err == nil && st.IsDir() {
			return guess
		}
	}
	if home := strings.TrimSpace(os.Getenv("HOME")); home != "" {
		return home
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return strings.TrimSpace(home)
	}
	return "/root"
}
