package kernel

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/desktop"
)

// TerminalDirectory 终端的系统与工作空间根（desktop.Manager 实现）；终端不必在线。
type TerminalDirectory interface {
	TerminalPlace(user, terminal string) (desktop.TerminalPlace, error)
}

// InstalledSource 某个 bot 的已装插件行（plugingit.Service 实现：bot 第一次读取时装上商店默认插件，或承接该用户尚未迁走的全局安装）。
type InstalledSource interface {
	ListBotPlugins(ctx context.Context, user, botID string) ([]store.UserPlugin, error)
}

// Kernel 插件内核：所有插件消费方经它解析、读设置与执行。
// 已装插件与各自的声明文件在数据库，按 bot 分；插件文件在终端工作空间的 autoai-plugins/<botID>/<name>/。
type Kernel struct {
	store        *store.Store
	installed    InstalledSource
	terminals    TerminalDirectory
	defaultModel config.Model
	// packages 解析过的插件包，键为 name@commit（同一提交的声明文件不变）。
	packages sync.Map
}

// New 构造内核；defaultModel 为会话未选模型服务商时使用的平台默认模型。
func New(st *store.Store, installed InstalledSource, terminals TerminalDirectory, defaultModel config.Model) *Kernel {
	return &Kernel{store: st, installed: installed, terminals: terminals, defaultModel: defaultModel}
}

// SessionTerminal 会话环境绑定的终端 id；未绑定为空串。
func SessionTerminal(env map[string]string) string {
	return strings.TrimSpace(env[desktop.EnvWorkspaceDevice])
}

// ResolveSession 按会话的 bot 与会话环境绑定的终端解析。bot_id 为空时插件集为空。
func (k *Kernel) ResolveSession(ctx context.Context, user, sessionID string, env map[string]string) (Bundle, error) {
	botID, err := k.store.SessionBotID(ctx, user, sessionID)
	if err != nil {
		return Bundle{}, err
	}
	return k.Resolve(ctx, user, botID, SessionTerminal(env))
}

// Resolve 解析这个 bot 的已装插件在该终端上的结果：每个插件的声明文件须通过契约校验、清单 name 与安装名一致、
// platforms 覆盖终端系统、会话环境声明自洽且键不与其它插件冲突；未通过的进 Bundle.Errors。
// botID 为空时返回空插件集。
func (k *Kernel) Resolve(ctx context.Context, user, botID, terminal string) (Bundle, error) {
	user = strings.TrimSpace(user)
	botID = strings.TrimSpace(botID)
	terminal = strings.TrimSpace(terminal)
	if user == "" || terminal == "" {
		return Bundle{}, errors.New("解析插件需要用户与终端")
	}
	place, err := k.terminals.TerminalPlace(user, terminal)
	if err != nil {
		return Bundle{}, fmt.Errorf("终端 %s: %w", terminal, err)
	}
	term := Terminal{ID: terminal, OS: place.OS, Workspace: place.WorkspaceRoot}
	b := Bundle{User: user, BotID: botID, Terminal: term}
	if botID == "" {
		b.ID = bundleID(user, botID, term, nil)
		return b, nil
	}
	rows, err := k.installed.ListBotPlugins(ctx, user, botID)
	if err != nil {
		return Bundle{}, err
	}
	for _, row := range rows {
		if row.FilesErr != "" {
			b.Errors = append(b.Errors, LoadError{Plugin: row.Name, Err: "声明文件: " + row.FilesErr})
			continue
		}
		p, err := k.loadPlugin(botID, row, term)
		if err != nil {
			b.Errors = append(b.Errors, LoadError{Plugin: row.Name, Err: err.Error()})
			continue
		}
		b.Plugins = append(b.Plugins, p)
	}
	sort.Slice(b.Plugins, func(i, j int) bool { return b.Plugins[i].Name() < b.Plugins[j].Name() })
	b.Plugins, b.Errors = claimNames(b.Plugins, b.Errors)
	b.ID = bundleID(user, botID, term, b.Plugins)
	return b, nil
}

func (k *Kernel) loadPlugin(botID string, row store.UserPlugin, term Terminal) (Plugin, error) {
	pkg, err := k.pkg(row)
	if err != nil {
		return Plugin{}, err
	}
	if pkg.Name != row.Name {
		return Plugin{}, fmt.Errorf("清单 name %q 与插件名不一致", pkg.Name)
	}
	if !pkg.Manifest.Supports(term.OS) {
		return Plugin{}, fmt.Errorf("不支持 %s 终端", term.OS)
	}
	p := Plugin{BotID: botID, Commit: row.Commit, Package: pkg, Grants: grantsOf(pkg.Manifest)}
	if err := checkEnvDecl(p); err != nil {
		return Plugin{}, err
	}
	if err := checkSubscriptions(p); err != nil {
		return Plugin{}, err
	}
	if err := checkListen(p); err != nil {
		return Plugin{}, err
	}
	return p, nil
}

// Installed 读这个 bot 已装插件的声明（不依赖终端在线），供 ingress 等按能力判定。
func (k *Kernel) Installed(ctx context.Context, user, botID, name string) (Plugin, error) {
	user, botID, name = strings.TrimSpace(user), strings.TrimSpace(botID), strings.TrimSpace(name)
	if user == "" || botID == "" || name == "" {
		return Plugin{}, ErrPluginNotInstalled{Plugin: name}
	}
	rows, err := k.installed.ListBotPlugins(ctx, user, botID)
	if err != nil {
		return Plugin{}, err
	}
	for _, row := range rows {
		if row.Name != name {
			continue
		}
		if row.FilesErr != "" {
			return Plugin{}, fmt.Errorf("插件 %s 声明文件: %s", name, row.FilesErr)
		}
		pkg, err := k.pkg(row)
		if err != nil {
			return Plugin{}, err
		}
		return Plugin{BotID: botID, Commit: row.Commit, Package: pkg, Grants: grantsOf(pkg.Manifest)}, nil
	}
	return Plugin{}, ErrPluginNotInstalled{Plugin: name}
}

func (k *Kernel) pkg(row store.UserPlugin) (plugins.Package, error) {
	key := row.Name + "@" + row.Commit
	if v, ok := k.packages.Load(key); ok {
		return v.(plugins.Package), nil
	}
	pkg, err := plugins.Load(row.Files)
	if err != nil {
		return plugins.Package{}, err
	}
	k.packages.Store(key, pkg)
	return pkg, nil
}
