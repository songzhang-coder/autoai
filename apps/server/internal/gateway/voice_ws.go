package gateway

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"autoai/agent/internal/access"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/httpx"
	"autoai/agent/internal/voice"

	"github.com/gorilla/websocket"
)

// handleVoiceWS 会话全双工语音媒体面：二进制 PCM/编解码帧 + JSON 控制。
func (s *Server) handleVoiceWS(w http.ResponseWriter, r *http.Request) {
	p, ok := access.Require(s.ctx, w, r, access.Web, access.Runner)
	if !ok {
		return
	}
	sessionID := strings.TrimSpace(r.URL.Query().Get("sessionId"))
	if sessionID == "" {
		httpx.Error(w, http.StatusBadRequest, fmt.Errorf("sessionId required"))
		return
	}
	hub := s.voiceHub()
	if hub == nil {
		httpx.Error(w, http.StatusInternalServerError, fmt.Errorf("voice hub unavailable"))
		return
	}
	if _, err := s.ctx.Runtime.AttachSession(r.Context(), app.SessionAttachRequest{
		UserID:    p.UserID,
		SessionID: sessionID,
		Mode:      app.SessionAttachBrowser,
	}); err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	if err := hub.AttachClient(r.Context(), sessionID, p.UserID, conn); err != nil {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, err.Error()), time.Now().Add(time.Second))
	}
}

func (s *Server) voiceHub() *voice.Hub {
	if s == nil || s.ctx == nil || s.ctx.Runtime == nil {
		return nil
	}
	type hasVoice interface {
		VoiceHub() *voice.Hub
	}
	if v, ok := s.ctx.Runtime.(hasVoice); ok {
		return v.VoiceHub()
	}
	return nil
}
