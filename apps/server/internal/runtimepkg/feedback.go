package runtimepkg

import (
	"errors"
	"net/http"
	"strings"

	"autoai/agent/internal/common/httpx"
	"autoai/agent/internal/common/store"
)

var feedbackCategories = map[string]bool{
	"bug":   true,
	"idea":  true,
	"other": true,
}

type feedbackBody struct {
	Category string `json:"category"`
	Title    string `json:"title"`
	Body     string `json:"body"`
}

// handleFeedback POST 提交 / GET 列出当前用户最近反馈。
func (m *Module) handleFeedback(w http.ResponseWriter, r *http.Request) {
	user, ok := m.requireUser(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodPost:
		m.createFeedback(w, r, user)
	case http.MethodGet:
		m.listFeedback(w, r, user)
	default:
		httpx.Error(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
	}
}

func (m *Module) createFeedback(w http.ResponseWriter, r *http.Request, user string) {
	var req feedbackBody
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, errors.New("invalid json"))
		return
	}
	category := strings.TrimSpace(req.Category)
	title := strings.TrimSpace(req.Title)
	body := strings.TrimSpace(req.Body)
	if !feedbackCategories[category] {
		httpx.Error(w, http.StatusBadRequest, errors.New("category 须为 bug、idea 或 other"))
		return
	}
	if title == "" || body == "" {
		httpx.Error(w, http.StatusBadRequest, errors.New("title 与 body 必填"))
		return
	}
	if len(title) > 200 {
		httpx.Error(w, http.StatusBadRequest, errors.New("title 过长"))
		return
	}
	if len(body) > 20000 {
		httpx.Error(w, http.StatusBadRequest, errors.New("body 过长"))
		return
	}
	row, err := m.ctx.Store.InsertUserFeedback(r.Context(), user, category, title, body)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	httpx.Created(w, row)
}

func (m *Module) listFeedback(w http.ResponseWriter, r *http.Request, user string) {
	rows, err := m.ctx.Store.ListUserFeedback(r.Context(), user, 20)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	if rows == nil {
		rows = []store.UserFeedback{}
	}
	httpx.List(w, rows, httpx.ListMeta{})
}
