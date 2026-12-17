package runtimepkg

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"autoai/agent/internal/common/httpx"
)

// 插件中心（原 plugin 插件 center 动作）平台化接口：
//
//	GET  /api/plugins/me
//	GET  /api/plugins/local?terminal=&fetch=
//	GET  /api/plugins/merge-requests?query=&page=
//	POST /api/plugins/merge-requests/merge
//	POST /api/plugins/merge-requests/close
//	POST /api/plugins/archive
//	GET  /api/plugins/is-maintainer
//	POST /api/plugins/{name}/merge-request?terminal=

func (m *Module) handlePluginMe(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet) {
		return
	}
	user, ok := m.requireUser(w, r)
	if !ok {
		return
	}
	info, err := m.git.Me(r.Context(), user)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	httpx.Success(w, info)
}

func (m *Module) handlePluginLocal(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet) {
		return
	}
	user, ok := m.requireUser(w, r)
	if !ok {
		return
	}
	botID, ok := m.requestBot(w, r, user)
	if !ok {
		return
	}
	terminal, ok := requestTerminal(w, r)
	if !ok {
		return
	}
	desk, err := m.desktop.Ensure(r.Context(), user, terminal)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	defer m.desktop.Release(user, desk.Target().Ref)
	if err := m.git.Prepare(r.Context(), user, desk); err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	rows, err := m.git.LocalStatus(r.Context(), desk, botID, r.URL.Query().Get("fetch"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	httpx.List(w, rows, httpx.ListMeta{})
}

func (m *Module) handlePluginMergeRequestsPaged(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet) {
		return
	}
	user, ok := m.requireUser(w, r)
	if !ok {
		return
	}
	page := queryInt(r.URL.Query().Get("page"), 1, 1, 1<<20)
	res, err := m.git.ListMergeRequests(r.Context(), user, r.URL.Query().Get("query"), page)
	if err != nil {
		httpx.Error(w, http.StatusBadGateway, err)
		return
	}
	httpx.Success(w, map[string]any{
		"items":      res.Items,
		"page":       res.Page,
		"nextPage":   res.NextPage,
		"total":      res.Total,
		"totalPages": res.TotalPages,
	})
}

type mrBody struct {
	ProjectID int64 `json:"projectId"`
	IID       int64 `json:"iid"`
}

func (m *Module) handlePluginMRMerge(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodPost) {
		return
	}
	user, ok := m.requireUser(w, r)
	if !ok {
		return
	}
	var body mrBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ProjectID == 0 || body.IID == 0 {
		httpx.Error(w, http.StatusBadRequest, errors.New("需要 projectId 与 iid"))
		return
	}
	out, err := m.git.MergeMergeRequest(r.Context(), user, body.ProjectID, body.IID)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	httpx.Success(w, map[string]any{"iid": out.IID, "state": "merged", "url": out.WebURL})
}

func (m *Module) handlePluginMRClose(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodPost) {
		return
	}
	user, ok := m.requireUser(w, r)
	if !ok {
		return
	}
	var body mrBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ProjectID == 0 || body.IID == 0 {
		httpx.Error(w, http.StatusBadRequest, errors.New("需要 projectId 与 iid"))
		return
	}
	out, err := m.git.CloseMergeRequest(r.Context(), user, body.ProjectID, body.IID)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	httpx.Success(w, map[string]any{"iid": out.IID, "state": "closed", "url": out.WebURL})
}

func (m *Module) handlePluginArchive(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodPost) {
		return
	}
	user, ok := m.requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		ProjectID json.Number `json:"projectId"`
		Name      string      `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	target := strings.TrimSpace(body.Name)
	if target == "" {
		target = strings.TrimSpace(body.ProjectID.String())
	}
	out, err := m.git.Archive(r.Context(), user, target)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	httpx.Success(w, out)
}

func (m *Module) handlePluginIsMaintainer(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet) {
		return
	}
	user, ok := m.requireUser(w, r)
	if !ok {
		return
	}
	okMaint, err := m.git.IsMaintainer(r.Context(), user)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	httpx.Success(w, okMaint)
}

func (m *Module) handlePluginSubmitMR(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodPost) {
		return
	}
	user, botID, terminal, name, ok := m.requestPluginName(w, r, "/merge-request")
	if !ok {
		return
	}
	var body struct {
		Title string `json:"title"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	desk, err := m.desktop.Ensure(r.Context(), user, terminal)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	defer m.desktop.Release(user, desk.Target().Ref)
	if err := m.git.Prepare(r.Context(), user, desk); err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	msg, err := m.git.SubmitMergeRequest(r.Context(), desk, user, botID, name, body.Title)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	httpx.Success(w, msg)
}

func (m *Module) handlePluginCenterPath(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/plugins/me":
		m.handlePluginMe(w, r)
	case "/api/plugins/local":
		m.handlePluginLocal(w, r)
	case "/api/plugins/merge-requests":
		m.handlePluginMergeRequestsPaged(w, r)
	case "/api/plugins/merge-requests/merge":
		m.handlePluginMRMerge(w, r)
	case "/api/plugins/merge-requests/close":
		m.handlePluginMRClose(w, r)
	case "/api/plugins/archive":
		m.handlePluginArchive(w, r)
	case "/api/plugins/is-maintainer":
		m.handlePluginIsMaintainer(w, r)
	default:
		http.NotFound(w, r)
	}
}
