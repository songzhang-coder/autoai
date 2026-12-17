package session

import (
	"net/http"

	"autoai/agent/internal/access"
	"autoai/agent/internal/common/httpx"
)

// handleCodeChanges GET /api/sessions/code-changes?sessionId=：
// 返回本会话文件变更详情（路径 + 增删行 + unified diff），供变更页内联展示。
func (m *Module) handleCodeChanges(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet) {
		return
	}
	scope, ok := access.RequireSession(m.ctx, w, r, r.URL.Query().Get("sessionId"), access.Web)
	if !ok {
		return
	}
	review, err := m.ctx.Store.ListSessionFileChangeReview(r.Context(), scope.UserID, scope.SessionID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	httpx.Success(w, map[string]any{
		"sessionId":  scope.SessionID,
		"files":      review.Files,
		"additions":  review.Additions,
		"deletions":  review.Deletions,
	})
}
