package auth

import (
	"net/http"
	"os"
	"strings"
)

const oauthStateCookie = "oauth_state"

// PublicOrigin 返回浏览器可达的本站根 URL，优先 AUTH_PUBLIC_URL。
func PublicOrigin(r *http.Request) string {
	if raw := strings.TrimSpace(os.Getenv("AUTH_PUBLIC_URL")); raw != "" {
		return strings.TrimRight(raw, "/")
	}
	return requestOrigin(r)
}

func requestOrigin(r *http.Request) string {
	scheme := "http"
	host := "127.0.0.1:8765"
	if r != nil {
		// 网关自己终止 TLS（无反向代理），以连接自身的协议为准。
		if r.TLS != nil {
			scheme = "https"
		}
		if h := strings.TrimSpace(r.Host); h != "" {
			host = h
		}
	}
	return scheme + "://" + host
}

func isSafeAppReturnPath(raw string) bool {
	path := strings.TrimSpace(raw)
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return false
	}
	if strings.Contains(path, "://") || strings.Contains(path, "\\") {
		return false
	}
	if path == "/login" || strings.HasSuffix(path, "/login.html") {
		return false
	}
	return true
}

func cookieSecure() bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(os.Getenv("AUTH_PUBLIC_URL"))), "https://")
}

func setOAuthStateCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   cookieSecure(),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(oauthStateTTL.Seconds()),
	})
}

func clearOAuthStateCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   cookieSecure(),
		SameSite: http.SameSiteLaxMode,
	})
}

func readOAuthStateCookie(r *http.Request) string {
	if r == nil {
		return ""
	}
	c, err := r.Cookie(oauthStateCookie)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(c.Value)
}
