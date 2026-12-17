package runtimepkg

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/common/httpx"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/plugingit"
)

// 已装插件记在数据库；安装、更新、卸载改数据库后让该终端的工作空间对齐。
// 插件相关接口都带 ?bot=<助手>&terminal=<终端>（必填）。
//
//	GET    /api/plugins/installed              已装插件列表
//	POST   /api/plugins/{name}/create          建商店仓库、上架并给当前用户安装
//	POST   /api/plugins/{name}/install         安装商店最新版本
//	POST   /api/plugins/{name}/update          更新到商店最新版本
//	DELETE /api/plugins/{name}                 卸载，并删除该终端工作空间里的插件目录

// installedPlugin 已装插件摘要：Error 为插件没能加载的原因，SyncError 为该终端工作空间没能对齐的原因。
type installedPlugin struct {
	Name            string `json:"name"`
	DisplayName     string `json:"displayName"`
	Description     string `json:"description"`
	Version         string `json:"version"`
	Commit          string `json:"commit"`
	Dir             string `json:"dir"`
	IconURL         string `json:"iconUrl,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable"`
	Error           string `json:"error,omitempty"`
	SyncError       string `json:"syncError,omitempty"`
}

// requestTerminal 请求里的终端（?terminal=，必填）。
func requestTerminal(w http.ResponseWriter, r *http.Request) (string, bool) {
	t := strings.TrimSpace(r.URL.Query().Get("terminal"))
	if t == "" {
		httpx.Error(w, http.StatusBadRequest, errors.New("terminal 必填"))
		return "", false
	}
	return t, true
}

func (m *Module) handleInstalled(w http.ResponseWriter, r *http.Request) {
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
	httpx.List(w, m.installedList(r.Context(), user, botID, terminal, b), httpx.ListMeta{})
}

func (m *Module) installedList(ctx context.Context, user, botID, terminal string, b kernel.Bundle) []installedPlugin {
	failed := m.git.SyncFailures(user, botID, terminal)
	iconQuery := "?bot=" + url.QueryEscape(botID) + "&terminal=" + url.QueryEscape(terminal)
	out := make([]installedPlugin, 0, len(b.Plugins)+len(b.Errors))
	for _, p := range b.Plugins {
		man := p.Package.Manifest
		item := installedPlugin{
			Name: p.Name(), DisplayName: man.DisplayName(), Description: man.Description,
			Version: p.Version(), Commit: p.Commit, Dir: p.Dir(), SyncError: failed[p.Name()],
		}
		if p.Package.Logo != nil {
			item.IconURL = "/api/plugins/" + p.Name() + "/icon" + iconQuery
		}
		out = append(out, item)
	}
	for _, e := range b.Errors {
		out = append(out, installedPlugin{Name: e.Plugin, DisplayName: e.Plugin, Error: e.Err, SyncError: failed[e.Plugin]})
	}
	var wg sync.WaitGroup
	for i := range out {
		if out[i].Commit == "" {
			continue
		}
		wg.Add(1)
		go func(item *installedPlugin) {
			defer wg.Done()
			if latest, err := m.git.LatestCommit(ctx, item.Name); err == nil {
				item.UpdateAvailable = latest != item.Commit
			}
		}(&out[i])
	}
	wg.Wait()
	return out
}

// handlePluginCreate POST /api/plugins/{name}/create?terminal=：建仓、上架并安装到当前用户。
func (m *Module) handlePluginCreate(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodPost) {
		return
	}
	user, botID, terminal, name, ok := m.requestPluginName(w, r, "/create")
	if !ok {
		return
	}
	if _, err := m.git.Create(r.Context(), user, botID, name); err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	m.respondPlugin(w, r, user, botID, terminal, name, m.alignPlugin(r.Context(), user, botID, terminal, name))
}

// alignPlugin 写凭据并把这一个已装插件克隆对齐到已装 commit。
func (m *Module) alignPlugin(ctx context.Context, user, botID, terminal, name string) error {
	desk, err := m.desktop.Ensure(ctx, user, terminal)
	if err != nil {
		return err
	}
	defer m.desktop.Release(user, desk.Target().Ref)
	if err := m.git.Prepare(ctx, user, desk); err != nil {
		return err
	}
	return m.git.AlignInstalled(ctx, user, botID, desk, name)
}

// handlePluginInstall POST /api/plugins/{name}/install|update?terminal=。
func (m *Module) handlePluginInstall(w http.ResponseWriter, r *http.Request, suffix string) {
	if !httpx.Method(w, r, http.MethodPost) {
		return
	}
	user, botID, terminal, name, ok := m.requestPluginName(w, r, suffix)
	if !ok {
		return
	}
	var err error
	if suffix == "/update" {
		_, err = m.git.Update(r.Context(), user, botID, name)
	} else {
		_, err = m.git.Install(r.Context(), user, botID, name)
	}
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	if m.ctx != nil {
		notifyBotRuntime(m.ctx.Runtime, r.Context(), user, botID)
	}
	m.respondPlugin(w, r, user, botID, terminal, name, m.alignPlugin(r.Context(), user, botID, terminal, name))
}

// handlePluginUninstall DELETE /api/plugins/{name}?terminal=。
func (m *Module) handlePluginUninstall(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodDelete) {
		return
	}
	user, botID, terminal, name, ok := m.requestPluginName(w, r, "")
	if !ok {
		return
	}
	if err := m.git.Uninstall(r.Context(), user, botID, name); err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	if m.ctx != nil {
		notifyBotRuntime(m.ctx.Runtime, r.Context(), user, botID)
	}
	syncErr := m.syncTerminal(r.Context(), user, botID, terminal, name)
	msg := ""
	if syncErr != nil {
		msg = syncErr.Error()
	}
	httpx.Success(w, map[string]any{"name": name, "syncError": msg})
}

// syncTerminal 就绪工作区并完成插件供给；remove 非空时再删掉该插件目录。
func (m *Module) syncTerminal(ctx context.Context, user, botID, terminal, remove string) error {
	desk, err := m.desktop.Ensure(ctx, user, terminal)
	if err != nil {
		return err
	}
	defer m.desktop.Release(user, desk.Target().Ref)
	if remove != "" {
		return plugingit.RemoveClone(ctx, desk, botID, remove)
	}
	return m.git.SyncBot(ctx, user, botID, desk)
}

// respondPlugin 返回安装或更新后的插件摘要；syncErr 为取得终端失败的原因。
func (m *Module) respondPlugin(w http.ResponseWriter, r *http.Request, user, botID, terminal, name string, syncErr error) {
	b, err := m.kernel.Resolve(r.Context(), user, botID, terminal)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	for _, item := range m.installedList(r.Context(), user, botID, terminal, b) {
		if item.Name != name {
			continue
		}
		if syncErr != nil {
			item.SyncError = syncErr.Error()
		}
		httpx.Success(w, item)
		return
	}
	httpx.Error(w, http.StatusInternalServerError, errors.New("安装后没有找到插件 "+name))
}

// requestBot 请求里的助手（?bot=，必填），且必须属于当前用户。
func (m *Module) requestBot(w http.ResponseWriter, r *http.Request, user string) (string, bool) {
	botID := strings.TrimSpace(r.URL.Query().Get("bot"))
	if botID == "" {
		httpx.Error(w, http.StatusBadRequest, errors.New("bot 必填"))
		return "", false
	}
	if m.ctx == nil || m.ctx.Store == nil {
		return botID, true
	}
	if _, err := m.ctx.Store.GetBot(r.Context(), user, botID); err != nil {
		httpx.Error(w, http.StatusNotFound, err)
		return "", false
	}
	return botID, true
}

// requestPluginName 解析 /api/plugins/{name}<suffix>?bot=&terminal=。
func (m *Module) requestPluginName(w http.ResponseWriter, r *http.Request, suffix string) (user, botID, terminal, name string, ok bool) {
	user, ok = m.requireUser(w, r)
	if !ok {
		return "", "", "", "", false
	}
	name = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/plugins/"), suffix))
	if !plugins.SafeName(name) {
		http.NotFound(w, r)
		return "", "", "", "", false
	}
	botID, ok = m.requestBot(w, r, user)
	if !ok {
		return "", "", "", "", false
	}
	terminal, ok = requestTerminal(w, r)
	if !ok {
		return "", "", "", "", false
	}
	return user, botID, terminal, name, true
}

// requestPlugin 解析 /api/plugins/{name}<suffix>?terminal=：当前用户在该终端上的已装插件。
func (m *Module) requestPlugin(w http.ResponseWriter, r *http.Request, suffix string) (user, terminal string, p kernel.Plugin, ok bool) {
	user, botID, terminal, name, ok := m.requestPluginName(w, r, suffix)
	if !ok {
		return "", "", kernel.Plugin{}, false
	}
	p, err := m.plugin(r.Context(), user, botID, terminal, name)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, err)
		return "", "", kernel.Plugin{}, false
	}
	return user, terminal, p, true
}
