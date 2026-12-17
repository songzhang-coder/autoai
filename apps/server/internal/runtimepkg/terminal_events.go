package runtimepkg

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
)

// terminalDirectory 按终端查询的在线列表与展示名；生产由 channel.Manager 实现。
type terminalDirectory interface {
	OnlineTerminals(userID string) []desktop.TerminalView
	TerminalLabel(userID, terminalID string) string
}

// 终端级调用状态。
const (
	TerminalCallRunning = "running"
	TerminalCallDone    = "done"
	TerminalCallError   = "error"
)

// TerminalCall 一次按终端投递的插件动作调用；同一（终端, 事件）只保留最近一次。
type TerminalCall struct {
	Terminal   string         `json:"terminal"`
	Event      string         `json:"event"`
	Action     string         `json:"action"`
	Status     string         `json:"status"`
	StartedAt  string         `json:"startedAt"`
	FinishedAt string         `json:"finishedAt,omitempty"`
	Result     map[string]any `json:"result,omitempty"`
	Error      string         `json:"error,omitempty"`
}

// terminalCallTimeLayout 固定宽度的 RFC3339 纳秒时间，列表可直接按字符串倒序。
const terminalCallTimeLayout = "2006-01-02T15:04:05.000000000Z07:00"

func terminalCallNow() string {
	return time.Now().UTC().Format(terminalCallTimeLayout)
}

type terminalRunKey struct {
	user     string
	botID    string
	plugin   string
	terminal string
}

type terminalTask struct {
	event  string
	botID  string
	plugin string
	action string
	input  map[string]any
}

type terminalRun struct {
	running bool
	pending *terminalTask
}

// terminalEvents 终端级投递的串行队列与最近调用记录，按用户隔离。
type terminalEvents struct {
	mu    sync.Mutex
	runs  map[terminalRunKey]*terminalRun
	calls map[string]TerminalCall
}

func newTerminalEvents() *terminalEvents {
	return &terminalEvents{
		runs:  map[terminalRunKey]*terminalRun{},
		calls: map[string]TerminalCall{},
	}
}

func terminalCallKey(user, plugin, terminal, event string) string {
	return user + "\x00" + plugin + "\x00" + terminal + "\x00" + event
}

func (e *terminalEvents) start(user string, key terminalRunKey, task terminalTask) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls[terminalCallKey(user, task.plugin, key.terminal, task.event)] = TerminalCall{
		Terminal:  key.terminal,
		Event:     task.event,
		Action:    task.action,
		Status:    TerminalCallRunning,
		StartedAt: terminalCallNow(),
	}
}

func (e *terminalEvents) finish(user string, key terminalRunKey, task terminalTask, result map[string]any, err error) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	call := e.calls[terminalCallKey(user, task.plugin, key.terminal, task.event)]
	call.Terminal = key.terminal
	call.Event = task.event
	call.Action = task.action
	call.FinishedAt = terminalCallNow()
	call.Result = result
	call.Error = ""
	if err != nil {
		call.Status = TerminalCallError
		call.Error = err.Error()
	} else {
		call.Status = TerminalCallDone
	}
	e.calls[terminalCallKey(user, task.plugin, key.terminal, task.event)] = call
}

func (e *terminalEvents) fail(user string, key terminalRunKey, task terminalTask, message string) {
	e.finish(user, key, task, nil, errors.New(message))
}

// takePending 取出排队中的下一次调用；没有时结束该队列。
func (e *terminalEvents) takePending(key terminalRunKey) (terminalTask, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	run := e.runs[key]
	if run == nil || run.pending == nil {
		delete(e.runs, key)
		return terminalTask{}, false
	}
	task := *run.pending
	run.pending = nil
	return task, true
}

// drop 丢弃排队中的调用并结束该队列（终端离线）。
func (e *terminalEvents) drop(key terminalRunKey) {
	e.mu.Lock()
	delete(e.runs, key)
	e.mu.Unlock()
}

func (e *terminalEvents) list(user, plugin, terminal string) []TerminalCall {
	e.mu.Lock()
	defer e.mu.Unlock()
	prefix := user + "\x00" + plugin + "\x00"
	out := make([]TerminalCall, 0, len(e.calls))
	for key, call := range e.calls {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		if terminal != "" && call.Terminal != terminal {
			continue
		}
		out = append(out, call)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartedAt != out[j].StartedAt {
			return out[i].StartedAt > out[j].StartedAt
		}
		if out[i].Terminal != out[j].Terminal {
			return out[i].Terminal < out[j].Terminal
		}
		return out[i].Event < out[j].Event
	})
	return out
}

// TerminalReady 终端上线且插件克隆已按已装版本对齐：在该终端投递 terminal.ready。
// 由网关在 device.register 之后异步调用，不等结果、不阻塞终端。
func (m *Module) TerminalReady(ctx context.Context, user, terminal string) {
	user, terminal = strings.TrimSpace(user), strings.TrimSpace(terminal)
	if m == nil || m.kernel == nil || user == "" || terminal == "" {
		return
	}
	desk, err := m.desktop.Ensure(ctx, user, terminal)
	if err != nil {
		slog.Warn("terminal.ready align plugins", "user", user, "terminal", terminal, "err", err)
		return
	}
	defer m.desktop.Release(user, desk.Target().Ref)
	if m.git != nil {
		if err := m.git.Provision(ctx, user, desk); err != nil {
			slog.Warn("terminal.ready align plugins", "user", user, "terminal", terminal, "err", err)
			return
		}
	}
	var botIDs []string
	if m.ctx != nil && m.ctx.Store != nil {
		botIDs, _ = m.ctx.Store.ListBotIDsForTerminal(ctx, user, terminal)
	}
	input := terminalEventInput(kernel.EventTerminalReady, nil)
	for _, botID := range botIDs {
		m.dispatchTerminalEvent(user, botID, terminal, kernel.EventTerminalReady, input, "")
	}
}

// PluginSettingsChanged 这个 bot 的插件设置保存成功：在它绑定的在线终端投递 plugin.settings.changed。
func (m *Module) PluginSettingsChanged(user, botID, plugin string, keys []string) {
	user, botID, plugin = strings.TrimSpace(user), strings.TrimSpace(botID), strings.TrimSpace(plugin)
	if m == nil || m.kernel == nil || user == "" || botID == "" || plugin == "" {
		return
	}
	terminal := ""
	if m.ctx != nil && m.ctx.Store != nil {
		if b, err := m.ctx.Store.GetBot(context.Background(), user, botID); err == nil {
			env, _ := m.ctx.Store.GetSessionOverrideEnv(context.Background(), user, b.SessionID)
			terminal = kernel.SessionTerminal(env)
		}
	}
	if terminal == "" {
		return
	}
	m.dispatchTerminalEvent(user, botID, terminal, kernel.EventPluginSettingsChanged, terminalEventInput(kernel.EventPluginSettingsChanged, keys), plugin)
}

// ReplayTerminalEvent 手动重放终端级事件：terminal 为 all 或空时投给全部在线终端。
func (m *Module) ReplayTerminalEvent(ctx context.Context, user, botID, plugin, event, terminal string) (int, error) {
	user, botID, plugin = strings.TrimSpace(user), strings.TrimSpace(botID), strings.TrimSpace(plugin)
	event, terminal = strings.TrimSpace(event), strings.TrimSpace(terminal)
	if m == nil || m.kernel == nil {
		return 0, errors.New("runtime unavailable")
	}
	if !kernel.IsTerminalEvent(event) {
		return 0, errors.New("不支持按终端重放的事件: " + event)
	}
	if _, err := m.kernel.Installed(ctx, user, botID, plugin); err != nil {
		return 0, err
	}
	td, ok := m.desktop.(terminalDirectory)
	if !ok || td == nil {
		return 0, errors.New("终端列表不可用")
	}
	targets := make([]string, 0, 1)
	if terminal == "" || strings.EqualFold(terminal, "all") {
		for _, view := range td.OnlineTerminals(user) {
			targets = append(targets, view.ID)
		}
	} else {
		found := false
		for _, view := range td.OnlineTerminals(user) {
			if view.ID == terminal {
				found = true
				break
			}
		}
		if !found {
			return 0, errors.New("终端未在线: " + terminal)
		}
		targets = append(targets, terminal)
	}
	input := terminalEventInput(event, nil)
	n := 0
	for _, id := range targets {
		n += m.dispatchTerminalEvent(user, botID, id, event, input, plugin)
	}
	return n, nil
}

// TerminalCalls 返回某插件按终端投递的最近调用；terminal 非空时只看该终端。
func (m *Module) TerminalCalls(user, plugin, terminal string) []TerminalCall {
	if m == nil || m.terminalEvents == nil {
		return []TerminalCall{}
	}
	return m.terminalEvents.list(user, plugin, terminal)
}

func terminalEventInput(event string, keys []string) map[string]any {
	input := map[string]any{"event": event}
	if event == kernel.EventPluginSettingsChanged {
		if keys == nil {
			keys = []string{}
		}
		input["keys"] = append([]string(nil), keys...)
	}
	return input
}

// dispatchTerminalEvent 解析终端上的插件，把订阅了 event 的动作排进终端级串行队列。
func (m *Module) dispatchTerminalEvent(user, botID, terminal, event string, input map[string]any, onlyPlugin string) int {
	b, err := m.kernel.Resolve(context.Background(), user, botID, terminal)
	if err != nil {
		slog.Warn("terminal event resolve", "user", user, "bot", botID, "terminal", terminal, "event", event, "err", err)
		return 0
	}
	n := 0
	for _, sub := range b.Subscribers(event, input) {
		if onlyPlugin != "" && sub.Plugin != onlyPlugin {
			continue
		}
		m.enqueueTerminalTask(terminalRunKey{user: user, botID: botID, plugin: sub.Plugin, terminal: terminal}, terminalTask{
			event: event, botID: botID, plugin: sub.Plugin, action: sub.Action, input: input,
		})
		n++
	}
	return n
}

// enqueueTerminalTask 同一（插件, 终端）串行：正在跑时只留一个待跑，新事件覆盖旧的待跑。
func (m *Module) enqueueTerminalTask(key terminalRunKey, task terminalTask) {
	if m.terminalEvents == nil {
		return
	}
	m.terminalEvents.mu.Lock()
	run := m.terminalEvents.runs[key]
	if run == nil {
		run = &terminalRun{}
		m.terminalEvents.runs[key] = run
	}
	if run.running {
		next := task
		run.pending = &next
		m.terminalEvents.mu.Unlock()
		return
	}
	run.running = true
	m.terminalEvents.mu.Unlock()
	go m.runTerminalQueue(key, task)
}

func (m *Module) runTerminalQueue(key terminalRunKey, task terminalTask) {
	for {
		if !m.terminalOnline(key.user, key.terminal) {
			m.terminalEvents.fail(key.user, key, task, "终端未在线")
			m.terminalEvents.drop(key)
			return
		}
		m.terminalEvents.start(key.user, key, task)
		data, err := m.executePluginAction(context.Background(), key.user, PluginActionRequest{
			BotID:         task.botID,
			Terminal:      key.terminal,
			Plugin:        task.plugin,
			Action:        task.action,
			Input:         task.input,
			TerminalEvent: true,
		})
		m.terminalEvents.finish(key.user, key, task, data, err)
		next, ok := m.terminalEvents.takePending(key)
		if !ok {
			return
		}
		task = next
	}
}

// terminalOnline 终端仍在该用户的在线列表里；未提供终端目录（单测）时按在线处理。
func (m *Module) terminalOnline(user, terminal string) bool {
	td, ok := m.desktop.(terminalDirectory)
	if !ok || td == nil {
		return true
	}
	for _, view := range td.OnlineTerminals(user) {
		if view.ID == terminal {
			return true
		}
	}
	return false
}

func (m *Module) terminalLabel(user, terminal string) string {
	if td, ok := m.desktop.(terminalDirectory); ok && td != nil {
		if label := strings.TrimSpace(td.TerminalLabel(user, terminal)); label != "" {
			return label
		}
	}
	return terminal
}
