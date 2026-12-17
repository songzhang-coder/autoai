package runtimepkg

import (
	"errors"
	"net/http"
	"sort"
	"strings"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/common/httpx"
	"autoai/agent/internal/kernel"
)

func (m *Module) handleContributions(w http.ResponseWriter, r *http.Request) {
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
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.Success(w, kernel.HostContributions(b))
}

// handleUserEnv 插件设置表单：GET 返回 settings.keys 在用户级的值（密钥为掩码）；
// PUT {env} 把提交值（掩码换回原值）作为 input.values 交给 settings.action 执行，脚本经 envPatch.user 写入，之后返回同 GET。
func (m *Module) handleUserEnv(w http.ResponseWriter, r *http.Request) {
	user, ok := m.requireUser(w, r)
	if !ok {
		return
	}
	plugin := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/user/env/"), "/")
	if !plugins.SafeName(plugin) {
		http.NotFound(w, r)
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
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	p, err := b.Find(plugin)
	if err != nil {
		var notInstalled kernel.ErrPluginNotInstalled
		if errors.As(err, &notInstalled) {
			httpx.Error(w, http.StatusForbidden, err)
			return
		}
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	if len(p.Package.UI.Settings.Keys) == 0 {
		httpx.Error(w, http.StatusForbidden, errors.New("plugin declares no settings form: "+plugin))
		return
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPut:
		var body struct {
			Env map[string]any `json:"env"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil {
			httpx.Error(w, http.StatusBadRequest, err)
			return
		}
		values, err := m.kernel.SettingsInput(r.Context(), b, plugin, body.Env)
		if err != nil {
			var denied kernel.ErrEnvWrite
			if errors.As(err, &denied) {
				httpx.Error(w, http.StatusBadRequest, err)
				return
			}
			httpx.Error(w, http.StatusInternalServerError, err)
			return
		}
		if _, err := m.executePluginAction(r.Context(), user, PluginActionRequest{
			BotID: botID, Terminal: terminal, Plugin: plugin, Action: p.Package.UI.Settings.Action,
			Input: map[string]any{"values": values},
		}); err != nil {
			var denied kernel.ErrEnvWrite
			var failed kernel.ErrAction
			if errors.As(err, &denied) || errors.As(err, &failed) {
				httpx.Error(w, http.StatusBadRequest, err)
				return
			}
			httpx.Error(w, http.StatusInternalServerError, err)
			return
		}
		// 设置已落库：在该用户全部在线终端投递 plugin.settings.changed，只触发本插件自己的订阅者。
		keys := make([]string, 0, len(body.Env))
		for key := range body.Env {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		go m.PluginSettingsChanged(user, botID, plugin, keys)
	default:
		httpx.Error(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	env, err := m.kernel.ReadUserEnv(r.Context(), b, plugin)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	httpx.Success(w, map[string]any{"plugin": plugin, "env": env})
}
