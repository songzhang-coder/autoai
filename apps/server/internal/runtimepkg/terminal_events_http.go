package runtimepkg

import (
	"net/http"
	"strings"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/common/httpx"
)

const terminalEventMarker = "/terminal-events/"

// handleTerminalCalls GET /api/plugins/{name}/terminal-calls[?terminal=<id>]：
// 该插件按终端投递事件的最近调用，按开始时间倒序。
func (m *Module) handleTerminalCalls(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet) {
		return
	}
	user, ok := m.requireUser(w, r)
	if !ok {
		return
	}
	name := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/plugins/"), "/terminal-calls"))
	if !plugins.SafeName(name) {
		http.NotFound(w, r)
		return
	}
	terminal := strings.TrimSpace(r.URL.Query().Get("terminal"))
	httpx.List(w, m.TerminalCalls(user, name, terminal), httpx.ListMeta{})
}

// handleTerminalEventReplay POST /api/plugins/{name}/terminal-events/{event}?terminal=<id|all>：
// 手动重放一次终端级事件（设置没变但需要重装时用）。
func (m *Module) handleTerminalEventReplay(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodPost) {
		return
	}
	user, ok := m.requireUser(w, r)
	if !ok {
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/plugins/")
	idx := strings.Index(rest, terminalEventMarker)
	if idx <= 0 {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimSpace(rest[:idx])
	event := strings.TrimSpace(rest[idx+len(terminalEventMarker):])
	if !plugins.SafeName(name) || event == "" || strings.Contains(event, "/") {
		http.NotFound(w, r)
		return
	}
	botID, ok := m.requestBot(w, r, user)
	if !ok {
		return
	}
	terminal := strings.TrimSpace(r.URL.Query().Get("terminal"))
	n, err := m.ReplayTerminalEvent(r.Context(), user, botID, name, event, terminal)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	httpx.Success(w, map[string]any{"plugin": name, "event": event, "dispatched": n})
}
