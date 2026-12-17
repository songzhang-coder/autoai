package runtimepkg

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"autoai/agent/internal/common/httpx"
)

// pluginUITokenTTL 插件页面令牌有效期；页面重新打开即重新签发。
const pluginUITokenTTL = 24 * time.Hour

const pluginUIPathPrefix = "/v/"

// pluginUIClaims 令牌授权读取的插件版本：插件 Name 在已装提交 Commit 上的文件。
type pluginUIClaims struct {
	Name   string `json:"n"`
	Commit string `json:"c"`
	Exp    int64  `json:"e"`
}

// loadPluginUIKey 读取插件页面令牌密钥，首次启动时生成并落盘，重启后已开页面的令牌仍有效。
func loadPluginUIKey(root string) ([]byte, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("WS_AGENTS_ROOT 为空")
	}
	path := filepath.Join(root, "plugin-ui.key")
	if data, err := os.ReadFile(path); err == nil {
		if len(data) < 32 {
			return nil, fmt.Errorf("%s 长度不足 32 字节", path)
		}
		return data, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, key, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

func (m *Module) signPluginUI(c pluginUIClaims) string {
	payload, _ := json.Marshal(c)
	mac := hmac.New(sha256.New, m.uiKey)
	mac.Write(payload)
	enc := base64.RawURLEncoding
	return enc.EncodeToString(payload) + "." + enc.EncodeToString(mac.Sum(nil))
}

func (m *Module) verifyPluginUI(token string, now time.Time) (pluginUIClaims, error) {
	var c pluginUIClaims
	body, sig, ok := strings.Cut(token, ".")
	if !ok {
		return c, errors.New("invalid token")
	}
	enc := base64.RawURLEncoding
	payload, err := enc.DecodeString(body)
	if err != nil {
		return c, errors.New("invalid token")
	}
	got, err := enc.DecodeString(sig)
	if err != nil {
		return c, errors.New("invalid token")
	}
	mac := hmac.New(sha256.New, m.uiKey)
	mac.Write(payload)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return c, errors.New("invalid token")
	}
	if err := json.Unmarshal(payload, &c); err != nil {
		return c, errors.New("invalid token")
	}
	if now.Unix() > c.Exp {
		return c, errors.New("token expired")
	}
	return c, nil
}

// handlePluginView 为插件内容页签发插件源上的地址：GET /api/plugins/{name}/view?entry=。
func (m *Module) handlePluginView(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet) {
		return
	}
	origin := m.ctx.Config.PluginOrigin
	if origin == "" || m.uiKey == nil {
		httpx.Error(w, http.StatusServiceUnavailable, errors.New("未配置 WS_PLUGIN_ORIGIN，插件页面无法加载"))
		return
	}
	_, _, p, ok := m.requestPlugin(w, r, "/view")
	if !ok {
		return
	}
	name := p.Name()
	rel, err := pluginRelPath(r.URL.Query().Get("entry"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, errors.New("entry 无效"))
		return
	}
	if _, err := m.git.RepoFile(r.Context(), name, p.Commit, rel); err != nil {
		httpx.Error(w, http.StatusNotFound, fmt.Errorf("插件 %s 缺少页面 %s: %w", name, rel, err))
		return
	}
	token := m.signPluginUI(pluginUIClaims{Name: name, Commit: p.Commit, Exp: time.Now().Add(pluginUITokenTTL).Unix()})
	page := origin + pluginUIPathPrefix + token + "/" + (&url.URL{Path: rel}).EscapedPath()
	httpx.Success(w, map[string]any{"url": page, "origin": origin})
}

// PluginUIHandler 配置了插件源时由网关调用：加载令牌密钥，返回插件源上唯一的处理器——
// 只按令牌读取已装插件版本（商店仓库在已装提交上）的静态文件，不认 Cookie、不暴露任何 API。
func (m *Module) PluginUIHandler() (http.Handler, error) {
	key, err := loadPluginUIKey(m.ctx.Config.AgentsRoot)
	if err != nil {
		return nil, fmt.Errorf("plugin ui key: %w", err)
	}
	m.uiKey = key
	return m.pluginUIHandler(), nil
}

func (m *Module) pluginUIHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rest, ok := strings.CutPrefix(r.URL.Path, pluginUIPathPrefix)
		if !ok {
			http.NotFound(w, r)
			return
		}
		token, rel, ok := strings.Cut(rest, "/")
		if !ok || rel == "" {
			http.NotFound(w, r)
			return
		}
		claims, err := m.verifyPluginUI(token, time.Now())
		if err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		clean, err := pluginRelPath(rel)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		data, err := m.git.RepoFile(r.Context(), claims.Name, claims.Commit, clean)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		contentType := mime.TypeByExtension(path.Ext(clean))
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	})
}
