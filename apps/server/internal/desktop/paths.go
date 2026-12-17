package desktop

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

// 工作区路径契约（client / local 共用）：
//   进入 Desktop.Read/Write/Exec.Dir 的工作区路径一律为相对工作区根的相对路径。
//   "" / "." = 工作区根；"a/b" = 根下 a/b。
//   设备绝对路径只在对接 ACP / 本机进程时用 WorkspacePath(WorkspaceRoot, rel) 生成。
// GuestWorkspaceRoot 仅作云桌容器内家目录与旧笔记绝对写法的解码别名，不当新路径生成源。

// GuestWorkspaceRoot Linux 云桌容器内工作区根（/home/autoai）。
const GuestWorkspaceRoot = "/home/autoai"

// GuestCursorAgentRoot Linux 宿主可选挂载的 Cursor CLI 路径（实现细节在 linuxhost）。
const GuestCursorAgentRoot = "/opt/autoai/cursor-agent"

// DesktopShortcutName 桌面上指向当前会话工作区的快捷名。
const DesktopShortcutName = "会话工作区"

// NormalizeWorkspaceRel 把路径收成相对工作区根的相对路径。
// workspaceRoot 非空时优先剥设备上报根；再剥云桌 guest 别名（旧笔记 / 容器内写法）。
func NormalizeWorkspaceRel(path string) (string, error) {
	return WorkspaceRel("", path)
}

// WorkspaceRel 按工作区根（可空）把 path 收成相对路径。
func WorkspaceRel(workspaceRoot, path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" || path == "." {
		return ".", nil
	}
	path = filepath.Clean(path)
	for _, root := range workspaceRoots(workspaceRoot) {
		if rel, ok := stripUnderRoot(path, root); ok {
			if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return "", fmt.Errorf("path escapes workspace: %s", path)
			}
			if rel == "." {
				return ".", nil
			}
			return filepath.ToSlash(rel), nil
		}
	}
	if filepath.IsAbs(path) {
		return "", fmt.Errorf("须为工作区相对路径: %s", path)
	}
	if path == ".." || strings.HasPrefix(path, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes workspace: %s", path)
	}
	return filepath.ToSlash(path), nil
}

func workspaceRoots(workspaceRoot string) []string {
	var roots []string
	if r := filepath.Clean(strings.TrimSpace(workspaceRoot)); r != "" && r != "." {
		roots = append(roots, r)
	}
	guest := filepath.Clean(GuestWorkspaceRoot)
	for _, r := range roots {
		if r == guest {
			return roots
		}
	}
	return append(roots, guest)
}

func stripUnderRoot(path, root string) (rel string, ok bool) {
	root = filepath.Clean(root)
	path = filepath.Clean(path)
	if path == root {
		return ".", true
	}
	prefix := root + string(filepath.Separator)
	if !strings.HasPrefix(path, prefix) {
		return "", false
	}
	return filepath.Clean(strings.TrimPrefix(path, prefix)), true
}

// GuestCWDForDesktop 把网关盘上的会话目录收成工作区相对路径（各 client 同一口径）。
func GuestCWDForDesktop(desk Desktop, hostAbs string) (string, error) {
	if desk == nil {
		return "", fmt.Errorf("desktop is required")
	}
	bindRoot := strings.TrimSpace(desk.BindRoot())
	if bindRoot == "" {
		return "", fmt.Errorf("workspace BindRoot is required")
	}
	hostAbs = strings.TrimSpace(hostAbs)
	if hostAbs == "" {
		return ".", nil
	}
	if rel, err := WorkspaceRel(bindRoot, hostAbs); err == nil {
		return rel, nil
	}
	// 客户端 BindRoot 是设备盘，网关 operDir 不在其上 → 工作区相对根。
	if desk.Target().IsClient() {
		return ".", nil
	}
	return "", fmt.Errorf("cwd outside workspace bind: %s", hostAbs)
}

// IsGuestPath 判断是否云桌 guest 别名下的绝对路径（旧笔记 / 容器内写法）。
func IsGuestPath(path string) bool {
	_, ok := stripUnderRoot(path, GuestWorkspaceRoot)
	return ok
}

// IsWorkspaceAbs 判断是否落在 workspaceRoot 或 guest 别名下的绝对路径。
func IsWorkspaceAbs(workspaceRoot, path string) bool {
	for _, root := range workspaceRoots(workspaceRoot) {
		if _, ok := stripUnderRoot(path, root); ok {
			return true
		}
	}
	return false
}

// HostCursorAgentRoot 返回宿主机 Cursor CLI 共享安装目录（含 cursor-agent 启动脚本与自带 node）。
func HostCursorAgentRoot(agentsRoot string) string {
	return filepath.Join(filepath.Clean(strings.TrimSpace(agentsRoot)), "cursor-agent")
}

// WorkspacePath 工作区相对路径（斜杠分隔）在终端上的绝对路径：按工作区根的路径分隔符拼接。
func WorkspacePath(root, rel string) string {
	root = strings.TrimSpace(root)
	rel = strings.Trim(path.Clean("/"+rel), "/")
	if rel == "" {
		return root
	}
	sep := "/"
	if strings.Contains(root, `\`) && !strings.Contains(root, "/") {
		sep = `\`
	}
	return strings.TrimRight(root, `/\`) + sep + strings.ReplaceAll(rel, "/", sep)
}

// GuestCJKFontPath 云桌面 / 用户侧 Linux runtime 中文出图唯一字体路径。
const GuestCJKFontPath = "/usr/share/fonts/truetype/autoai/CJKSans.ttc"

// GuestRuntimeEnv 运行时进程在终端上看到的环境：复制 env（含安装配置的 AUTOAI_HTTP_ORIGIN）。
func GuestRuntimeEnv(env map[string]string, desk Desktop) (map[string]string, error) {
	_ = desk
	out := make(map[string]string, len(env)+1)
	for k, v := range env {
		out[k] = v
	}
	if strings.TrimSpace(out["AUTOAI_CJK_FONT"]) == "" {
		out["AUTOAI_CJK_FONT"] = GuestCJKFontPath
	}
	return out, nil
}
