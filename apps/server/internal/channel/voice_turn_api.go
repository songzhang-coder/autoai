package channel

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"

	"autoai/agent/internal/access"
	"autoai/agent/internal/common/httpx"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/voice"
)

const maxVoiceTurnBytes = 25 << 20

// handleVoiceTurn POST /api/sessions/voice/turn?sessionId=
// multipart field "file"：按会话 LLM_*（Realtime）走语音模型一轮作答，返回文本（IM 不合成音频）。
func (m *IngressModule) handleVoiceTurn(w http.ResponseWriter, r *http.Request) {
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
	if err := r.ParseMultipartForm(maxVoiceTurnBytes); err != nil {
		httpx.Error(w, http.StatusBadRequest, fmt.Errorf("multipart: %w", err))
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, fmt.Errorf("file required: %w", err))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxVoiceTurnBytes+1))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	if len(data) == 0 {
		httpx.Error(w, http.StatusBadRequest, fmt.Errorf("file empty"))
		return
	}
	if len(data) > maxVoiceTurnBytes {
		httpx.Error(w, http.StatusBadRequest, fmt.Errorf("file exceeds 25MB"))
		return
	}
	mime := ""
	if hdr != nil {
		mime = hdr.Header.Get("Content-Type")
	}
	baseline := kernel.PromptSection(env, kernel.KeyPromptBaseline)
	duty := kernel.PromptSection(env, kernel.KeyPromptSessionRules)
	instructions := voice.BuildVoiceIMInstructions(baseline, duty, "")
	speech, err := voice.CompleteTurn(r.Context(), cfg, instructions, data, mime)
	if err != nil {
		httpx.Error(w, http.StatusBadGateway, err)
		return
	}
	out := map[string]any{
		"ok":        true,
		"sessionId": sessionID,
		"model":     cfg.Model,
		"text":      speech.Text,
	}
	if len(speech.Audio) > 0 {
		out["mime"] = speech.MIME
		out["ext"] = speech.Ext
		out["audioBase64"] = base64.StdEncoding.EncodeToString(speech.Audio)
	}
	httpx.JSON(w, http.StatusOK, out)
}
