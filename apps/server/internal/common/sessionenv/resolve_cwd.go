package sessionenv

import (
	"path/filepath"
	"strings"
)

// ResolveCWD 把会话 CWD 环境变量解析成绝对目录路径，是 CWD 口径的唯一实现。
//
// 口径：CWD 就是相对用户工作区的单段名，默认 "."；
// 插件可覆盖这个环境变量；git 插件 clone、Agent 文件工具、文件插件面板都按 CWD 落点。
// 不支持绝对路径。只算路径，目录由工作空间 desk.Mkdir 创建。
//
// 解析规则（name 为 CWD 去空白后的值）：
//   - 空或 "."：落点 = workspaceDir（用户工作区根；设备侧为上报的 WorkspaceRoot）。
//   - 单段相对名：落点 = workspaceDir/<name>。
//   - 非法（含 /\\.. 或为绝对路径）：返回 ok=false。
//
// workspaceDir 为空时返回 ok=false（无落点）。
func ResolveCWD(cwd, workspaceDir string) (string, bool) {
	base := strings.TrimSpace(workspaceDir)
	name := strings.TrimSpace(cwd)

	// 归一：空视为 "."。
	if name == "" {
		name = "."
	}

	if base == "" {
		return "", false
	}

	// 不支持绝对路径。
	if filepath.IsAbs(name) {
		return "", false
	}

	// 相对名必须是单段。
	if name == ".." || strings.ContainsAny(name, `/\`) {
		return "", false
	}

	// "."  → workspaceDir（用户工作区根）。
	// name → workspaceDir/<name>。
	dir := base
	if name != "." {
		dir = filepath.Join(base, name)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	return abs, true
}
