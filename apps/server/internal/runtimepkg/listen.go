package runtimepkg

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/plugincontract"
)

// listenDevice 拉起在线工作区。
type listenDevice interface {
	EnsureDevice(ctx context.Context, userID, deviceID string) (desktop.Desktop, error)
}

// listenPlugin 对齐 listen 自己的那一个已装插件。
type listenPlugin interface {
	Enabled() bool
	Prepare(ctx context.Context, userID string, desk desktop.Desktop) error
	AlignInstalled(ctx context.Context, user, botID string, desk desktop.Desktop, name string) error
}

// listenWorkspace 拉起终端，并只对齐这次 listen 的插件。
func (m *Module) listenWorkspace(ctx context.Context, user, botID, terminal, plugin string) (desktop.Desktop, error) {
	var git listenPlugin
	if m.git != nil {
		git = m.git
	}
	return openListenWorkspace(ctx, user, botID, terminal, plugin, m.desktop, git)
}

func openListenWorkspace(ctx context.Context, user, botID, terminal, plugin string, desks desktopEnsurer, git listenPlugin) (desktop.Desktop, error) {
	if git != nil && git.Enabled() {
		if dev, ok := desks.(listenDevice); ok {
			desk, err := dev.EnsureDevice(ctx, user, terminal)
			if err != nil {
				return nil, fmt.Errorf("ensure workspace: %w", err)
			}
			if err := git.Prepare(ctx, user, desk); err != nil {
				desks.Release(user, desk.Target().Ref)
				return nil, err
			}
			if err := git.AlignInstalled(ctx, user, botID, desk, plugin); err != nil {
				desks.Release(user, desk.Target().Ref)
				return nil, err
			}
			return desk, nil
		}
	}
	desk, err := desks.Ensure(ctx, user, terminal)
	if err != nil {
		return nil, fmt.Errorf("ensure workspace: %w", err)
	}
	return desk, nil
}

// ListenRun 一条已拉起的 listen 进程；Wait 结束后释放工作区引用。
type ListenRun struct {
	proc    *kernel.ListenProc
	release func()
	once    sync.Once
}

func (r *ListenRun) Wait() error {
	if r == nil {
		return nil
	}
	defer r.releaseOnce()
	if r.proc == nil {
		return nil
	}
	return r.proc.Wait()
}

func (r *ListenRun) Kill() error {
	if r == nil || r.proc == nil {
		return nil
	}
	return r.proc.Kill()
}

func (r *ListenRun) releaseOnce() {
	r.once.Do(func() {
		if r.release != nil {
			r.release()
		}
	})
}

// StartListenAction 在用户会话绑定的工作区拉起插件 listen 动作并保持。
// channelBindingsJSON / wakeBindingsJSON 分别写入 AUTOAI_CHANNEL_BINDINGS 与 AUTOAI_WAKE_BINDINGS。
// botID 非空时写入 AUTOAI_BOT_ID，listen 标记带上 bot，同用户多助手可并存。
func (m *Module) StartListenAction(ctx context.Context, user, sessionID, plugin, action string, channelBindingsJSON, wakeBindingsJSON, botID string) (*ListenRun, error) {
	plugin, action = strings.TrimSpace(plugin), strings.TrimSpace(action)
	botID = strings.TrimSpace(botID)
	if !plugins.SafeName(plugin) || action == "" {
		return nil, errors.New("plugin and action required")
	}
	terminal, stored, err := m.actionScope(ctx, user, sessionID, "")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(terminal) == "" {
		return nil, errors.New("listen 需要会话绑定工作区")
	}
	if botID == "" && m.ctx != nil && m.ctx.Store != nil {
		botID, err = m.ctx.Store.SessionBotID(ctx, user, sessionID)
		if err != nil {
			return nil, err
		}
	}
	b, err := m.kernel.Resolve(ctx, user, botID, terminal)
	if err != nil {
		return nil, err
	}
	if err := b.Allow(plugin, kernel.CapInvoke, plugin); err != nil {
		return nil, err
	}
	p, err := b.Find(plugin)
	if err != nil {
		return nil, err
	}
	spec, declared := p.Package.Manifest.AutoAI.Runtime.Actions[action]
	if !declared {
		return nil, fmt.Errorf("插件 %s 未声明动作 %s", plugin, action)
	}
	env, err := m.kernel.PluginEnv(ctx, b, p.Name(), stored)
	if err != nil {
		return nil, err
	}
	env = m.withActionGatewayEnv(user, sessionID, env)
	if strings.TrimSpace(channelBindingsJSON) == "" {
		channelBindingsJSON = "[]"
	}
	if strings.TrimSpace(wakeBindingsJSON) == "" {
		wakeBindingsJSON = "[]"
	}
	env["AUTOAI_CHANNEL_BINDINGS"] = channelBindingsJSON
	env["AUTOAI_WAKE_BINDINGS"] = wakeBindingsJSON
	if botID != "" {
		env["AUTOAI_BOT_ID"] = botID
	}

	desk, err := m.listenWorkspace(ctx, user, botID, terminal, p.Name())
	if err != nil {
		return nil, err
	}
	released := false
	release := func() {
		if released {
			return
		}
		released = true
		m.desktop.Release(user, desk.Target().Ref)
	}
	cwd, err := desktop.NormalizeWorkspaceRel(env[kernel.KeyCWD])
	if err != nil {
		release()
		return nil, err
	}
	listenTag := desktop.ListenTagValue(user, p.Name(), botID)
	clearPriorListen(ctx, desk, p.Dir(), listenTag)
	request := plugincontract.ActionRequest{Input: map[string]any{}, Env: env}
	request.Session = &plugincontract.ActionSession{
		ID:        strings.TrimSpace(sessionID),
		Workspace: desk.WorkspaceRoot(),
		Cwd:       desktop.WorkspacePath(desk.WorkspaceRoot(), cwd),
	}
	request.Terminal = plugincontract.ActionTerminal{ID: terminal, Os: b.Terminal.OS, Workspace: desk.WorkspaceRoot()}

	proc, err := kernel.StartListen(ctx, kernel.ActionExec{
		Terminal: desk,
		OS:       b.Terminal.OS,
		Dir:      p.Dir(),
		Plugin:   p.Name(),
		Action:   action,
		Spec:     spec,
		Request:  request,
		ProcEnv:  map[string]string{desktop.ListenTagEnvKey: listenTag},
		Log: func(line string) {
			slog.Info("plugin listen", "plugin", p.Name(), "action", action, "bot", botID, "line", line)
		},
	})
	if err != nil {
		release()
		return nil, err
	}
	return &ListenRun{proc: proc, release: release}, nil
}

// clearPriorListen 起新 listen 前收掉同标记的旧写入进程。
func clearPriorListen(ctx context.Context, desk desktop.Desktop, pluginDir, listenTag string) {
	if desk == nil {
		return
	}
	if err := desk.KillTagged(desktop.ListenTagEnvKey, listenTag); err != nil {
		slog.Warn("plugin listen pre-start kill tagged", "tag", listenTag, "err", err)
	}
	pluginDir = strings.TrimSpace(pluginDir)
	if pluginDir == "" {
		return
	}
	// 尚未打上 AUTOAI_LISTEN_KEY 的旧 listen.py：按插件 cwd + cmdline 收尸。
	_, _ = desk.Exec(ctx, desktop.ExecReq{
		Dir: pluginDir,
		Argv: []string{"python3", "-c", `import os, signal
want = os.getcwd()
for name in os.listdir("/proc"):
    if not name.isdigit():
        continue
    pid = int(name)
    try:
        if os.readlink("/proc/%d/cwd" % pid) != want:
            continue
        with open("/proc/%d/cmdline" % pid, "rb") as f:
            cmd = f.read().replace(b"\0", b" ")
        if b"scripts/listen.py" not in cmd:
            continue
        os.kill(pid, signal.SIGKILL)
    except Exception:
        pass
`},
		TimeoutMs: 5000,
	})
}
