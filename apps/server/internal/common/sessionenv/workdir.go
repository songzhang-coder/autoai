package sessionenv

import "strings"

// WorkDir 会话工作目录：只认 CWD。
func WorkDir(env map[string]string) string {
	if env == nil {
		return ""
	}
	return strings.TrimSpace(env["CWD"])
}
