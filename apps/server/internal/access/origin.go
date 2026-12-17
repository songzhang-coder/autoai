package access

import (
	"net/http"
	"net/url"
	"strings"

	"autoai/agent/internal/auth"
)

// SameOrigin 浏览器带 Origin 的请求必须来自本站；插件源与同站子域都会带 Cookie（SameSite=Lax），只能靠 Origin 拦截。
// 不带 Origin 的是原生客户端代理、runner 与同源 GET。
func SameOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	return normalizeOrigin(origin) != "" && normalizeOrigin(origin) == normalizeOrigin(auth.PublicOrigin(r))
}

func normalizeOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port := u.Port(); port != "" && !(scheme == "https" && port == "443") && !(scheme == "http" && port == "80") {
		host += ":" + port
	}
	return scheme + "://" + host
}
