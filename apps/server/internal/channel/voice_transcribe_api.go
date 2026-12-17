package channel

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"autoai/agent/internal/access"
	"autoai/agent/internal/common/httpx"
	"autoai/agent/internal/voice"
)

const maxTranscribeBytes = 25 << 20

// handleVoiceTranscribe POST /api/sessions/voice/transcribe?sessionId=
// multipart field "file"：按会话 LLM_*（Realtime）用语音模型转写。
func (m *IngressModule) handleVoiceTranscribe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.Error(w, http.StatusMethodNotAllowed, fmt.Errorf("method not allowed"))
		return
	}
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
	env, err := m.ctx.Store.GetSessionOverrideEnv(r.Context(), p.UserID, sessionID)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	env = withDefaultModel(env, m.ctx.Config.DefaultModel)
	cfg, err := voice.ConfigFromEnv(env)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	if err := r.ParseMultipartForm(maxTranscribeBytes); err != nil {
		httpx.Error(w, http.StatusBadRequest, fmt.Errorf("multipart: %w", err))
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, fmt.Errorf("file required: %w", err))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxTranscribeBytes+1))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	if len(data) == 0 {
		httpx.Error(w, http.StatusBadRequest, fmt.Errorf("file empty"))
		return
	}
	if len(data) > maxTranscribeBytes {
		httpx.Error(w, http.StatusBadRequest, fmt.Errorf("file exceeds 25MB"))
		return
	}
	mime := ""
	if hdr != nil {
		mime = hdr.Header.Get("Content-Type")
	}
	text, err := voice.Transcribe(r.Context(), cfg, data, mime)
	if err != nil {
		httpx.Error(w, http.StatusBadGateway, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"text":      text,
		"sessionId": sessionID,
		"model":     cfg.Model,
	})
}
