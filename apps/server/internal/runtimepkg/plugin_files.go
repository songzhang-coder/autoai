package runtimepkg

import (
	"errors"
	"net/http"
	"path"
	"strings"

	"autoai/agent/internal/common/httpx"
)

func (m *Module) handlePluginIcon(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet) {
		return
	}
	_, _, p, ok := m.requestPlugin(w, r, "/icon")
	if !ok {
		return
	}
	logo := p.Package.Logo
	if logo == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", logo.ContentType)
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(logo.Data)
}

// pluginRelPath 规整插件包内相对路径（斜杠分隔）：拒绝绝对路径、逃逸与 .git 等目录。
func pluginRelPath(rel string) (string, error) {
	rel = strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(rel), `\`, "/"), "./")
	if rel == "" || strings.Contains(rel, "\x00") || strings.HasPrefix(rel, "/") || strings.Contains(rel, ":") {
		return "", errors.New("invalid path")
	}
	clean := path.Clean(rel)
	if clean != rel || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("invalid path")
	}
	for _, seg := range strings.Split(clean, "/") {
		if seg == ".git" || seg == "node_modules" || seg == "__pycache__" {
			return "", errors.New("invalid path")
		}
	}
	return clean, nil
}
