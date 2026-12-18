package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"autoai/agent/internal/common/app"
)

// loginCycleMux 准备启用 WS_LOCAL_LOGIN=1 的测试网关（已 Init + 路由已注册）。
func loginCycleMux(t *testing.T, buf *bytes.Buffer) (*Module, *httptest.Server) {
	t.Helper()
	t.Setenv("WS_LOCAL_LOGIN", "1")
	DestroyWebSession(localDevSessionToken)
	m, appCtx, _ := newAuthTestContext(t, buf)
	if err := m.Init(appCtx); err != nil {
		t.Fatalf("init: %v", err)
	}
	mux := http.NewServeMux()
	if err := m.RegisterRoutes(mux); err != nil {
		t.Fatalf("register routes: %v", err)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(func() {
		srv.Close()
		DestroyWebSession(localDevSessionToken)
	})
	return m, srv
}

func doReq(t *testing.T, client *http.Client, method, url string, cookie *http.Cookie) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	return resp
}

func authCookieFrom(t *testing.T, resp *http.Response) *http.Cookie {
	t.Helper()
	for _, c := range resp.Cookies() {
		if c.Name == wsAuthCookieName {
			return c
		}
	}
	return nil
}

func meLocalLogin(t *testing.T, client *http.Client, base string, cookie *http.Cookie) (int, bool, string) {
	t.Helper()
	resp := doReq(t, client, http.MethodGet, base+"/api/auth/me", cookie)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, false, ""
	}
	var body struct {
		Data struct {
			LocalLogin bool `json:"localLogin"`
			User       struct {
				ID string `json:"id"`
			} `json:"user"`
		} `json:"data"`
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode me: %v", err)
	}
	return resp.StatusCode, body.Data.LocalLogin, body.Data.User.ID
}

// TestLocalLoginCycleAfterLogout 覆盖「logout → 再次本机登录 → logout → 再登录」完整循环。
func TestLocalLoginCycleAfterLogout(t *testing.T) {
	var buf bytes.Buffer
	m, srv := loginCycleMux(t, &buf)
	ctx := context.Background()
	client := srv.Client()

	// 启动初始化已创建 local-dev。
	if _, ok, err := m.store().GetWebSession(ctx, localDevSessionToken); err != nil || !ok {
		t.Fatalf("init should provision local-dev: ok=%v err=%v", ok, err)
	}

	cookie := &http.Cookie{Name: wsAuthCookieName, Value: localDevSessionToken}
	for round := 1; round <= 2; round++ {
		// 1) 登出：200 + ok，库中 local-dev 被删，旧 cookie 的 /me 变 401。
		resp := doReq(t, client, http.MethodPost, srv.URL+"/api/auth/logout", cookie)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("round %d logout status=%d want 200", round, resp.StatusCode)
		}
		if _, ok, err := m.store().GetWebSession(ctx, localDevSessionToken); err != nil || ok {
			t.Fatalf("round %d local-dev should be deleted after logout: ok=%v err=%v", round, ok, err)
		}
		if code, _, _ := meLocalLogin(t, client, srv.URL, cookie); code != http.StatusUnauthorized {
			t.Fatalf("round %d me after logout status=%d want 401", round, code)
		}

		// 2) 再次本机登录：302 + 种 cookie（不能要求重启网关）。
		resp = doReq(t, client, http.MethodGet, srv.URL+"/api/auth/local/login", nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusFound {
			t.Fatalf("round %d local/login status=%d want 302", round, resp.StatusCode)
		}
		if loc := resp.Header.Get("Location"); loc != "/" {
			t.Fatalf("round %d local/login redirect=%q want /", round, loc)
		}
		newCookie := authCookieFrom(t, resp)
		if newCookie == nil || newCookie.Value != localDevSessionToken {
			t.Fatalf("round %d local/login did not set %s cookie: %+v", round, wsAuthCookieName, newCookie)
		}
		if _, ok, err := m.store().GetWebSession(ctx, localDevSessionToken); err != nil || !ok {
			t.Fatalf("round %d local-dev should be recreated by local/login: ok=%v err=%v", round, ok, err)
		}

		// 3) 新 cookie 的 /api/auth/me 返回 localLogin=true 且 user.id=local。
		code, localLogin, userID := meLocalLogin(t, client, srv.URL, newCookie)
		if code != http.StatusOK || !localLogin || userID != "local" {
			t.Fatalf("round %d me after re-login code=%d localLogin=%v userID=%q", round, code, localLogin, userID)
		}
	}
}

// TestLocalLoginRecreatesExpiredLocalDevSession 验证 local-dev 过期后也能通过登录重建。
func TestLocalLoginRecreatesExpiredLocalDevSession(t *testing.T) {
	var buf bytes.Buffer
	m, srv := loginCycleMux(t, &buf)
	ctx := context.Background()
	DestroyWebSession(localDevSessionToken)
	if err := m.store().DeleteWebSession(ctx, localDevSessionToken); err != nil {
		t.Fatalf("delete local-dev: %v", err)
	}
	client := srv.Client()
	resp := doReq(t, client, http.MethodGet, srv.URL+"/api/auth/local/login", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("local/login after expiry status=%d want 302", resp.StatusCode)
	}
	cookie := authCookieFrom(t, resp)
	if cookie == nil {
		t.Fatal("local/login after expiry did not set cookie")
	}
	if code, localLogin, userID := meLocalLogin(t, client, srv.URL, cookie); code != http.StatusOK || !localLogin || userID != "local" {
		t.Fatalf("me after expiry re-login code=%d localLogin=%v userID=%q", code, localLogin, userID)
	}
}

// TestLocalLoginStillDisabledWithoutEnv 确认开关关闭时本机登录入口仍不可用。
func TestLocalLoginStillDisabledWithoutEnv(t *testing.T) {
	DestroyWebSession(localDevSessionToken)
	m := NewModule()
	m.ctx = &app.AppContext{}
	mux := http.NewServeMux()
	if err := m.RegisterRoutes(mux); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WS_LOCAL_LOGIN", "")
	req := httptest.NewRequest(http.MethodGet, "/api/auth/local/login", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d want 404 when WS_LOCAL_LOGIN disabled", rec.Code)
	}
	if strings.Contains(rec.Body.String(), localDevSessionToken) {
		t.Fatal("disabled response should not mention local-dev")
	}
}
