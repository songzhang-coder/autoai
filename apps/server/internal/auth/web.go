package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/httpx"
	"autoai/agent/internal/common/store"

	"github.com/google/uuid"
)

const (
	wsAuthCookieName    = "ws_auth"
	webSessionTTL       = 12 * time.Hour
	errNotAuthenticated = "未登录"
	errUserIDMismatch   = "userId 与当前登录用户不一致"
)

type webSession struct {
	User      string
	Provider  string
	ExpiresAt time.Time
}

var (
	sessionMu       sync.RWMutex
	sessions        = map[string]webSession{}
	webSessionStore *store.Store
)

// ConfigureWebSessionStore 接入持久化；网关启动时由 auth.Module 注入。
func ConfigureWebSessionStore(st *store.Store) {
	webSessionStore = st
}

// CreateWebSessionWithProvider 创建带登录来源的网页会话，并写入数据库（有 Store 时）。
func CreateWebSessionWithProvider(user, provider string) string {
	token := uuid.NewString()
	expires := time.Now().Add(webSessionTTL)
	rec := webSession{
		User:      strings.TrimSpace(user),
		Provider:  strings.TrimSpace(provider),
		ExpiresAt: expires,
	}
	sessionMu.Lock()
	sessions[token] = rec
	sessionMu.Unlock()
	if webSessionStore != nil {
		_ = webSessionStore.UpsertWebSession(context.Background(), store.WebSessionRecord{
			Token:     token,
			UserID:    rec.User,
			Provider:  rec.Provider,
			ExpiresAt: expires,
		})
	}
	return token
}

// ResolveWebSessionMeta 校验 token 并返回用户名与登录来源；优先内存，miss 时读库。
func ResolveWebSessionMeta(token string) (user, provider string, ok bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", "", false
	}
	sessionMu.RLock()
	session, found := sessions[token]
	sessionMu.RUnlock()
	if found {
		if time.Now().After(session.ExpiresAt) {
			DestroyWebSession(token)
			return "", "", false
		}
		return session.User, session.Provider, true
	}
	if webSessionStore == nil {
		return "", "", false
	}
	rec, ok, err := webSessionStore.GetWebSession(context.Background(), token)
	if err != nil || !ok {
		return "", "", false
	}
	sessionMu.Lock()
	sessions[token] = webSession{
		User:      rec.UserID,
		Provider:  rec.Provider,
		ExpiresAt: rec.ExpiresAt,
	}
	sessionMu.Unlock()
	return rec.UserID, rec.Provider, true
}

// DestroyWebSession 删除网页登录态（内存 + 库）。
func DestroyWebSession(token string) {
	token = strings.TrimSpace(token)
	sessionMu.Lock()
	delete(sessions, token)
	sessionMu.Unlock()
	if webSessionStore != nil {
		_ = webSessionStore.DeleteWebSession(context.Background(), token)
	}
}

// ResolveWebSession 校验 token 并返回登录用户名。
func ResolveWebSession(token string) (string, bool) {
	user, _, ok := ResolveWebSessionMeta(token)
	return user, ok
}

// ResolveWebUser 从 ws_auth Cookie 解析当前登录用户。
func ResolveWebUser(r *http.Request) (string, error) {
	if r == nil {
		return "", errors.New(errNotAuthenticated)
	}
	cookie, err := r.Cookie(wsAuthCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return "", errors.New(errNotAuthenticated)
	}
	user, _, ok := ResolveWebSessionMeta(strings.TrimSpace(cookie.Value))
	if !ok {
		return "", errors.New(errNotAuthenticated)
	}
	normalized, err := app.NormalizeWorkspaceUserID(user)
	if err != nil {
		return "", errors.New(errNotAuthenticated)
	}
	return normalized, nil
}

// RequireWebUser 要求已登录，否则写 401 并返回 false。
func RequireWebUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	user, err := ResolveWebUser(r)
	if err != nil {
		httpx.Error(w, http.StatusUnauthorized, err)
		return "", false
	}
	return user, true
}

// RequireMatchingQueryUserID 校验 query 中的 userId 与当前登录用户一致。
func RequireMatchingQueryUserID(r *http.Request, currentUser string) error {
	raw := strings.TrimSpace(r.URL.Query().Get("userId"))
	if raw == "" {
		return nil
	}
	userID, err := app.NormalizeWorkspaceUserID(raw)
	if err != nil {
		return err
	}
	if userID != currentUser {
		return errors.New(errUserIDMismatch)
	}
	return nil
}

// SetWsAuthCookie 写入 ws_auth Cookie。
func SetWsAuthCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     wsAuthCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   cookieSecure(),
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearWsAuthCookie 清除 ws_auth Cookie。
func ClearWsAuthCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     wsAuthCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   cookieSecure(),
		SameSite: http.SameSiteLaxMode,
	})
}
