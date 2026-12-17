package session

import (
	"errors"
	"net/http"
	"strings"

	"autoai/agent/internal/access"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/httpx"
)

// handleSessionEvent POST /api/sessions/events?sessionId=：宿主界面与会话里的脚本经此发事件，内核匹配订阅者并投递。
func (m *Module) handleSessionEvent(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodPost) {
		return
	}
	sessionID := strings.TrimSpace(r.URL.Query().Get("sessionId"))
	if _, ok := access.RequireSession(m.ctx, w, r, sessionID, access.Web, access.Runner); !ok {
		return
	}
	var req app.EventRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	if m.ctx.Runtime == nil {
		httpx.Error(w, http.StatusServiceUnavailable, errors.New("runtime is not ready"))
		return
	}
	out, err := m.ctx.Runtime.EmitEvent(r.Context(), sessionID, req)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	httpx.Success(w, out)
}
