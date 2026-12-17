// Package access 是 HTTP/WS 入口唯一的身份与会话授权层：
// Resolve 只回答「调用方是谁」，Session 回答「这个会话归不归调用方」。
// 明文 HTTP 口（内部）：X-AutoAI-Session-Id 对应已附着会话即为 runner。
// TLS 口（外部）：Cookie 登录用户。
package access

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"autoai/agent/internal/auth"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/httpx"
)

// Kind 调用方类别。
type Kind string

const (
	// Web 浏览器 Cookie 登录用户。
	Web Kind = "web"
	// Runner 会话 runner 进程，明文 HTTP 口按会话认身。
	Runner Kind = "runner"
)

const sessionIDHeader = "X-AutoAI-Session-Id"

// InternalHTTP 是否走明文 HTTP 口（网关 TLS 旁路 / 本机开发）。
func InternalHTTP(r *http.Request) bool {
	return r != nil && r.TLS == nil
}

// Principal 已鉴权的调用方。
type Principal struct {
	Kind      Kind
	UserID    string
	SessionID string
}

// Scope 已授权的会话：后续工作区、env、store 调用只用这里的 UserID。
type Scope struct {
	UserID    string
	SessionID string
}

var (
	// ErrUnauthenticated 未带任何有效凭据。
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrForbidden 凭据有效但调用方类别不允许访问该入口。
	ErrForbidden = errors.New("forbidden")
	// ErrSessionNotFound 会话不存在或不属于调用方（两者对外不可区分）。
	ErrSessionNotFound = errors.New("session not found")
)

// Status 把本包错误映射为 HTTP 状态码。
func Status(err error) int {
	switch {
	case errors.Is(err, ErrUnauthenticated):
		return http.StatusUnauthorized
	case errors.Is(err, ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, ErrSessionNotFound):
		return http.StatusNotFound
	default:
		return http.StatusInternalServerError
	}
}

// RequestSessionID 读请求声明的会话：query sessionId 优先，其次 X-AutoAI-Session-Id。
func RequestSessionID(r *http.Request) string {
	if sid := strings.TrimSpace(r.URL.Query().Get("sessionId")); sid != "" {
		return sid
	}
	return strings.TrimSpace(r.Header.Get(sessionIDHeader))
}

// Resolve 解析调用方。明文口带会话头则认 runner；否则 Cookie。
func Resolve(ctx *app.AppContext, r *http.Request) (Principal, error) {
	if InternalHTTP(r) {
		if sessionID := strings.TrimSpace(r.Header.Get(sessionIDHeader)); sessionID != "" {
			if ctx == nil || ctx.Runtime == nil {
				return Principal{}, ErrUnauthenticated
			}
			sess, ok := ctx.Runtime.SessionContext(sessionID)
			if !ok || strings.TrimSpace(sess.UserID) == "" {
				return Principal{}, ErrUnauthenticated
			}
			return Principal{Kind: Runner, UserID: strings.TrimSpace(sess.UserID), SessionID: sessionID}, nil
		}
	}
	user, err := auth.ResolveWebUser(r)
	if err != nil {
		return Principal{}, ErrUnauthenticated
	}
	return Principal{Kind: Web, UserID: user}, nil
}

// Require 解析调用方并校验类别；失败时已写响应。
func Require(ctx *app.AppContext, w http.ResponseWriter, r *http.Request, kinds ...Kind) (Principal, bool) {
	p, resolved := principalFrom(r)
	var err error
	if !resolved {
		p, err = Resolve(ctx, r)
	}
	if err == nil && !allowed(p.Kind, kinds) {
		err = ErrForbidden
	}
	if err != nil {
		httpx.Error(w, Status(err), err)
		return Principal{}, false
	}
	return p, true
}

// Session 校验会话归属：Web 须是会话主人；Runner 只能访问声明的会话。
func Session(ctx context.Context, store SessionOwners, p Principal, sessionID string) (Scope, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return Scope{}, ErrSessionNotFound
	}
	switch p.Kind {
	case Runner:
		if sessionID != p.SessionID {
			return Scope{}, ErrSessionNotFound
		}
		return Scope{UserID: p.UserID, SessionID: sessionID}, nil
	case Web:
		owner, err := store.ResolveSessionOwnerUser(ctx, sessionID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && owner != p.UserID) {
			return Scope{}, ErrSessionNotFound
		}
		if err != nil {
			return Scope{}, err
		}
		return Scope{UserID: owner, SessionID: sessionID}, nil
	default:
		return Scope{}, ErrForbidden
	}
}

// SessionOwners 会话归属真相源（*store.Store）。
type SessionOwners interface {
	ResolveSessionOwnerUser(ctx context.Context, sessionID string) (string, error)
}

// RequireSession 解析调用方并授权指定会话；失败时已写响应。
func RequireSession(ctx *app.AppContext, w http.ResponseWriter, r *http.Request, sessionID string, kinds ...Kind) (Scope, bool) {
	p, ok := Require(ctx, w, r, kinds...)
	if !ok {
		return Scope{}, false
	}
	scope, err := Session(r.Context(), ctx.Store, p, sessionID)
	if err != nil {
		httpx.Error(w, Status(err), err)
		return Scope{}, false
	}
	return scope, true
}

func allowed(kind Kind, kinds []Kind) bool {
	for _, k := range kinds {
		if k == kind {
			return true
		}
	}
	return false
}
