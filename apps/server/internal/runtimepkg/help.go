package runtimepkg

import (
	"net/http"
	"sort"
	"strings"

	"autoai/agent/internal/common/httpx"
)

// helpPluginDoc 已装插件的用法文档（有 docs/usage.md 才出现）。
type helpPluginDoc struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Markdown    string `json:"markdown"`
}

// handleHelpDocs GET /api/help/docs?terminal=：当前终端已装且带用法文档的插件。
func (m *Module) handleHelpDocs(w http.ResponseWriter, r *http.Request) {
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
	b, err := m.kernel.Resolve(r.Context(), user, botID, terminal)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	plugins := make([]helpPluginDoc, 0)
	for _, p := range b.Plugins {
		md := strings.TrimSpace(p.Package.UsageMarkdown)
		if md == "" {
			continue
		}
		man := p.Package.Manifest
		plugins = append(plugins, helpPluginDoc{
			Name:        p.Name(),
			DisplayName: man.DisplayName(),
			Markdown:    md,
		})
	}
	sort.Slice(plugins, func(i, j int) bool {
		return plugins[i].DisplayName < plugins[j].DisplayName
	})
	httpx.Success(w, map[string]any{"plugins": plugins})
}
