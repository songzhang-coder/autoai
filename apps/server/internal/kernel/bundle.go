// Package kernel 插件内核：解析、环境、事件、授权与执行；只认契约，不认插件名。
package kernel

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"strings"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/desktop"
)

// Terminal 解析所针对的终端：id（docker 或客户端设备号）、系统与终端上的工作空间根（客户端离线且从未上报时为空）。
type Terminal struct {
	ID        string `json:"id"`
	OS        string `json:"os"`
	Workspace string `json:"workspace"`
}

// Path 工作空间相对路径在该终端上的绝对路径。
func (t Terminal) Path(rel string) string { return desktop.WorkspacePath(t.Workspace, rel) }

// PathListSep 终端上环境变量路径列表的分隔符。
func (t Terminal) PathListSep() string {
	if t.OS == "windows" {
		return ";"
	}
	return ":"
}

// Plugin 解析结果中的一个已装插件：已通过契约校验的包、工作空间克隆要对齐的 commit 与授予的能力。
type Plugin struct {
	BotID   string
	Commit  string
	Package plugins.Package
	Grants  []Capability
}

// Name 插件名，也是该插件设置的命名空间。
func (p Plugin) Name() string { return p.Package.Name }

// Dir 插件在工作空间里的目录（相对工作空间根）：autoai-plugins/<botID>/<name>。
func (p Plugin) Dir() string {
	if p.BotID == "" {
		return path.Join(plugins.WorkspaceDir, p.Name())
	}
	return plugins.PluginCloneDir(p.BotID, p.Name())
}

// Version 清单版本。
func (p Plugin) Version() string { return p.Package.Manifest.Version }

// LoadError 某个已装插件未进入解析结果的原因。
type LoadError struct {
	Plugin string `json:"plugin"`
	Err    string `json:"message"`
}

func (e LoadError) Error() string { return fmt.Sprintf("插件 %s: %s", e.Plugin, e.Err) }

// Bundle 某个 bot 在某终端上的插件解析结果；同一会话一轮对话内所有消费方读同一份。
type Bundle struct {
	ID       string
	User     string
	BotID    string
	Terminal Terminal
	Plugins  []Plugin // 按插件名排序
	Errors   []LoadError
}

// ErrPluginNotInstalled 解析结果里没有该插件。
type ErrPluginNotInstalled struct{ Plugin string }

func (e ErrPluginNotInstalled) Error() string { return "插件未安装: " + e.Plugin }

// Find 按插件名查找；已安装但未通过加载时返回其 LoadError。
func (b Bundle) Find(name string) (Plugin, error) {
	name = strings.TrimSpace(name)
	for _, p := range b.Plugins {
		if p.Name() == name {
			return p, nil
		}
	}
	for _, e := range b.Errors {
		if e.Plugin == name {
			return Plugin{}, e
		}
	}
	return Plugin{}, ErrPluginNotInstalled{Plugin: name}
}

// Packages 解析结果中的插件包，供运行时适配器使用。
func (b Bundle) Packages() []plugins.Package {
	out := make([]plugins.Package, 0, len(b.Plugins))
	for _, p := range b.Plugins {
		out = append(out, p.Package)
	}
	return out
}

// bundleID 由用户、bot、终端与各插件 name@commit 决定；任一插件 commit 变化即换 ID。
func bundleID(user, botID string, terminal Terminal, list []Plugin) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s", user, botID, terminal.ID, terminal.OS, terminal.Workspace)
	for _, p := range list {
		fmt.Fprintf(h, "\x00%s@%s", p.Name(), p.Commit)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
