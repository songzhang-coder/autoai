package session

import (
	"errors"
	"net/http"
	"strings"

	"autoai/agent/internal/access"
	"autoai/agent/internal/common/httpx"
)

// handlePluginCalls 列出会话里某插件绑定页签的工具调用，页签打开时据此展示历史调用。
func (m *Module) handlePluginCalls(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet) {
		return
	}
	q := r.URL.Query()
	sessionID := strings.TrimSpace(q.Get("sessionId"))
	plugin := strings.TrimSpace(q.Get("plugin"))
	if sessionID == "" || plugin == "" {
		httpx.Error(w, http.StatusBadRequest, errors.New("sessionId and plugin are required"))
		return
	}
	if _, ok := access.RequireSession(m.ctx, w, r, sessionID, access.Web, access.Runner); !ok {
		return
	}
	calls, err := m.ctx.Store.ListPluginCalls(r.Context(), sessionID, plugin)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	httpx.Success(w, map[string]any{"calls": calls})
}
