package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"autoai/agent/internal/access"
	"autoai/agent/internal/common/httpx"
)

// LiveController 由装配层注入。打开或关掉一条桌面活会话。
type LiveController interface {
	Start(ctx context.Context, userID, sessionID, deviceID, text string) error
	Stop(sessionID string)
}

type liveBody struct {
	DeviceID string `json:"deviceId"`
	Text     string `json:"text"`
}

// SetLiveController 注入活会话控制器。
func (m *Module) SetLiveController(c LiveController) {
	if m == nil {
		return
	}
	m.live = c
}

// handleLive POST/DELETE /api/sessions/live?sessionId=
func (m *Module) handleLive(w http.ResponseWriter, r *http.Request) {
	p, ok := access.Require(m.ctx, w, r, access.Web, access.Runner)
	if !ok {
		return
	}
	sessionID := strings.TrimSpace(r.URL.Query().Get("sessionId"))
	if sessionID == "" {
		httpx.Error(w, http.StatusBadRequest, fmt.Errorf("sessionId required"))
		return
	}
	if _, err := access.Session(r.Context(), m.ctx.Store, p, sessionID); err != nil {
		httpx.Error(w, access.Status(err), err)
		return
	}
	if m.live == nil {
		httpx.Error(w, http.StatusInternalServerError, fmt.Errorf("live controller unavailable"))
		return
	}
	switch r.Method {
	case http.MethodDelete:
		m.live.Stop(sessionID)
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	case http.MethodPost:
		var body liveBody
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		if len(strings.TrimSpace(string(raw))) > 0 {
			if err := json.Unmarshal(raw, &body); err != nil {
				httpx.Error(w, http.StatusBadRequest, fmt.Errorf("invalid json: %w", err))
				return
			}
		}
		env, err := m.ctx.Store.GetSessionOverrideEnv(r.Context(), p.UserID, sessionID)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, err)
			return
		}
		deviceID := strings.TrimSpace(body.DeviceID)
		if deviceID == "" {
			deviceID = strings.TrimSpace(env["WS_WORKSPACE_DEVICE"])
		}
		if deviceID == "" {
			httpx.Error(w, http.StatusBadRequest, fmt.Errorf("deviceId required (body or WS_WORKSPACE_DEVICE)"))
			return
		}
		if err := m.live.Start(r.Context(), p.UserID, sessionID, deviceID, body.Text); err != nil {
			httpx.Error(w, http.StatusBadRequest, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "deviceId": deviceID})
		return
	default:
		httpx.Error(w, http.StatusMethodNotAllowed, fmt.Errorf("method not allowed"))
	}
}
