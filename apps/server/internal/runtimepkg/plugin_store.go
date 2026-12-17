package runtimepkg

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"autoai/agent/internal/common/httpx"
	"autoai/agent/internal/plugingit"
)

// GET /api/plugins/store?terminal=&query=&page=&pageSize=  商店一页（插件群组下未归档的仓库），标出当前用户已装的。

const (
	storeDefaultPageSize = 20
	storeMaxPageSize     = 100
)

// storePlugin 商店条目；IconURL 只给已装插件（平台按已装提交提供图标）。
type storePlugin struct {
	plugingit.StoreItem
	Installed bool   `json:"installed"`
	IconURL   string `json:"iconUrl,omitempty"`
}

func (m *Module) handleStore(w http.ResponseWriter, r *http.Request) {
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
	q := r.URL.Query()
	page := queryInt(q.Get("page"), 1, 1, 1<<20)
	size := queryInt(q.Get("pageSize"), storeDefaultPageSize, 1, storeMaxPageSize)
	res, err := m.git.Store(r.Context(), q.Get("query"), page, size)
	if err != nil {
		httpx.Error(w, http.StatusBadGateway, err)
		return
	}
	rows, err := m.git.ListBotPlugins(r.Context(), user, botID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	installed := make(map[string]bool, len(rows))
	for _, row := range rows {
		installed[row.Name] = true
	}
	iconQuery := "?bot=" + url.QueryEscape(botID) + "&terminal=" + url.QueryEscape(terminal)
	out := make([]storePlugin, 0, len(res.Items))
	for _, item := range res.Items {
		row := storePlugin{StoreItem: item, Installed: installed[item.Name]}
		if row.Installed {
			row.IconURL = "/api/plugins/" + item.Name + "/icon" + iconQuery
		}
		out = append(out, row)
	}
	httpx.List(w, out, httpx.ListMeta{Total: &res.Total, Page: &res.Page, PageSize: &res.PageSize})
}

// queryInt 查询参数里的整数，缺省或不合法时取 def，并限制在 [lo, hi]。
func queryInt(raw string, def, lo, hi int) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	return max(lo, min(n, hi))
}
