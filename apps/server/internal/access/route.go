package access

import (
	"context"
	"net/http"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/httpx"
)

type principalKey struct{}

// Handle 注册需要平台凭据的路由：进入 handler 前已解析调用方并校验类别，Principal 存入请求上下文。
// 所有路由必须经 Handle 或 HandlePublic 注册（见 route_test.go），新增接口不能绕开作用域声明。
func Handle(ctx *app.AppContext, mux *http.ServeMux, pattern string, kinds []Kind, h http.HandlerFunc) {
	if len(kinds) == 0 {
		panic("access.Handle " + pattern + ": kinds required; use HandlePublic for public routes")
	}
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		p, err := Resolve(ctx, r)
		if err == nil && !allowed(p.Kind, kinds) {
			err = ErrForbidden
		}
		if err != nil {
			httpx.Error(w, Status(err), err)
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, p)))
	})
}

// HandlePublic 注册不经平台凭据的路由：登录、健康检查、静态资源，以及自带凭据校验的设备通道。
func HandlePublic(mux *http.ServeMux, pattern string, h http.HandlerFunc) {
	mux.HandleFunc(pattern, h)
}

// Kinds 构造允许的调用方类别列表。
func Kinds(kinds ...Kind) []Kind {
	return kinds
}

func principalFrom(r *http.Request) (Principal, bool) {
	p, ok := r.Context().Value(principalKey{}).(Principal)
	return p, ok
}

// PrincipalFrom 从请求上下文取出 Handle 已写入的调用方（含 UserID）。
// 平台 MCP 工具层用它在无会话时拿到登录用户。
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	if ctx == nil {
		return Principal{}, false
	}
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}
