package desktop

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"autoai/agent/internal/access"
	"autoai/agent/internal/common/httpx"
)

type voiceLoopbackBody struct {
	DeviceID       string `json:"deviceId"`
	CaptureDevice  string `json:"captureDevice"`
	PlaybackDevice string `json:"playbackDevice"`
}

// handleVoiceLoopback POST/DELETE /api/sessions/voice/loopback?sessionId=
func (m *Module) handleVoiceLoopback(w http.ResponseWriter, r *http.Request) {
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
	reg := m.mgr.Devices()
	if reg == nil {
		httpx.Error(w, http.StatusInternalServerError, fmt.Errorf("device registry unavailable"))
		return
	}

	switch r.Method {
	case http.MethodDelete:
		reg.CloseVoiceLoopback(sessionID)
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	case http.MethodPost:
		var body voiceLoopbackBody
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
		// Linux 桌面装配的通式设备名；macOS/Windows 用 contains 匹配同名虚拟声卡亦可。
		capture := strings.TrimSpace(body.CaptureDevice)
		playback := strings.TrimSpace(body.PlaybackDevice)
		if capture == "" {
			capture = "AutoAI Speaker"
		}
		if playback == "" {
			playback = "AutoAI Mic"
		}
		sid, err := reg.OpenVoiceLoopback(r.Context(), p.UserID, deviceID, sessionID, capture, playback)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "sid": sid, "deviceId": deviceID})
		return
	default:
		httpx.Error(w, http.StatusMethodNotAllowed, fmt.Errorf("method not allowed"))
	}
}
