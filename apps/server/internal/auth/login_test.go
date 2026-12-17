package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/testdb"
)

func TestOAuthStateRoundTrip(t *testing.T) {
	token := putOAuthState(oauthState{Provider: ProviderSSO, Redirect: "/tasks", DeviceID: "dev-1"})
	item, ok := takeOAuthState(token)
	if !ok {
		t.Fatal("expected state")
	}
	if item.Provider != ProviderSSO || item.DeviceID != "dev-1" || item.Redirect != "/tasks" {
		t.Fatalf("%+v", item)
	}
	if _, ok := takeOAuthState(token); ok {
		t.Fatal("state should be single use")
	}
}

func TestUpsertIdentityMergesGoogleSSOEmail(t *testing.T) {
	t.Setenv("SSO_MAIL_DOMAIN", "example.com")
	suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
	name, email := "alice-"+suffix, "alice-"+suffix+"@example.com"
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	first, created, err := UpsertIdentity(ctx, st, ProviderSSO, name, email, "Alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("first sso user should be created")
	}
	if first.ID != name {
		t.Fatalf("sso id=%q", first.ID)
	}
	again, created, err := UpsertIdentity(ctx, st, ProviderSSO, name, email, "Alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if created || again.ID != name {
		t.Fatalf("second sso login created=%v id=%q", created, again.ID)
	}
	second, created, err := UpsertIdentity(ctx, st, ProviderGoogle, "google-sub-"+name, email, "Alice G", "")
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("google merge should reuse alice")
	}
	if second.ID != name {
		t.Fatalf("google should merge onto alice, got %q", second.ID)
	}
}

func TestProvidersAndSSOStart(t *testing.T) {
	t.Setenv("SSO_OIDC_CLIENT_ID", "cid")
	t.Setenv("SSO_OIDC_CLIENT_SECRET", "sec")
	t.Setenv("SSO_OIDC_AUTH_URL", "https://idp.example.com/authorize")
	t.Setenv("SSO_OIDC_TOKEN_URL", "https://idp.example.com/token")
	t.Setenv("SSO_OIDC_USERINFO_URL", "https://idp.example.com/userinfo")
	m := NewModule()
	m.ctx = &app.AppContext{}
	mux := http.NewServeMux()
	if err := m.RegisterRoutes(mux); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/auth/providers", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("providers status %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), ProviderSSO) {
		t.Fatalf("body=%s", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/auth/sso/start?device=abc&redirect=/tasks", nil)
	req.Host = "example.test"
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("start status %d", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if !strings.Contains(loc, "idp.example.com/authorize") {
		t.Fatalf("location=%s", loc)
	}
	startURL, err := url.Parse(loc)
	if err != nil {
		t.Fatal(err)
	}
	q := startURL.Query()
	if q.Get("response_type") != "code" || q.Get("client_id") != "cid" {
		t.Fatalf("oidc query=%v", q)
	}
	if q.Get("code_challenge") == "" || q.Get("state") == "" {
		t.Fatalf("missing pkce/state: %v", q)
	}
	if !strings.Contains(q.Get("redirect_uri"), "/api/auth/sso/callback") {
		t.Fatalf("redirect_uri=%s", q.Get("redirect_uri"))
	}

	req = httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{}`))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusGone {
		t.Fatalf("legacy login status %d", rec.Code)
	}

	t.Setenv("GOOGLE_CLIENT_ID", "")
	t.Setenv("GOOGLE_CLIENT_SECRET", "")
	req = httptest.NewRequest(http.MethodGet, "/api/auth/google/start", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("google without config status %d", rec.Code)
	}
}

func TestPublicOriginUsesAuthPublicURL(t *testing.T) {
	t.Setenv("AUTH_PUBLIC_URL", "https://autoai.example.com/")
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if got := PublicOrigin(req); got != "https://autoai.example.com" {
		t.Fatalf("origin=%s", got)
	}
	if !cookieSecure() {
		t.Fatal("https public url should mark cookies Secure")
	}
}

func TestIsSafeAppReturnPath(t *testing.T) {
	if !isSafeAppReturnPath("/tasks") {
		t.Fatal("/tasks")
	}
	if isSafeAppReturnPath("/login") {
		t.Fatal("/login should be rejected")
	}
	if isSafeAppReturnPath("https://evil") {
		t.Fatal("absolute url")
	}
}

func TestUserAPIMap(t *testing.T) {
	got := UserAPIMap("bob", ProviderGoogle, User{DisplayName: "Bob", Email: "b@x.com"})
	if got["id"] != "bob" || got["email"] != "b@x.com" || got["provider"] != ProviderGoogle {
		t.Fatalf("%v", got)
	}
}

func TestSSOCallbackWithoutCodeRedirectsLogin(t *testing.T) {
	m := NewModule()
	m.ctx = &app.AppContext{}
	mux := http.NewServeMux()
	if err := m.RegisterRoutes(mux); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/auth/sso/callback", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("status %d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "/login?error=") {
		t.Fatalf("location=%s", loc)
	}
}

func TestFinishBrowserLoginDesktopReturnsAppScheme(t *testing.T) {
	m := NewModule()
	device := StartDesktopLogin()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	m.finishBrowserLogin(rec, req, User{ID: "alice", Provider: ProviderSSO}, false, device, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, DesktopAppReturnURL) {
		t.Fatalf("missing app return url: %s", body)
	}
	if !strings.Contains(body, device) {
		t.Fatalf("missing device: %s", body)
	}
	if strings.Contains(body, "location.href") {
		t.Fatal("return page must not navigate away with autoai://")
	}
	if !strings.Contains(body, "可以关闭此页") {
		t.Fatalf("missing close-page copy: %s", body)
	}
	if _, _, ready, expired, done := PollDesktopLogin(device); !ready || expired || done {
		t.Fatalf("desktop login ready=%v expired=%v done=%v", ready, expired, done)
	}
	if !DesktopLoginApproved(device) {
		t.Fatal("approved window should survive poll")
	}
}

func TestFinishBrowserLoginWebContinuesToWork(t *testing.T) {
	m := NewModule()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	m.finishBrowserLogin(rec, req, User{ID: "alice", Provider: ProviderSSO}, false, "", "/tasks")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "/tasks") {
		t.Fatalf("body=%s", body)
	}
	if strings.Contains(body, DesktopAppReturnURL) {
		t.Fatal("web login should not open desktop scheme")
	}
}

func TestProvidersListsLocalLoginWhenEnabled(t *testing.T) {
	t.Setenv("SSO_OIDC_CLIENT_ID", "")
	t.Setenv("SSO_OIDC_ISSUER", "")
	t.Setenv("GOOGLE_CLIENT_ID", "")
	t.Setenv("GOOGLE_CLIENT_SECRET", "")
	m := NewModule()
	m.ctx = &app.AppContext{}
	mux := http.NewServeMux()
	if err := m.RegisterRoutes(mux); err != nil {
		t.Fatal(err)
	}
	get := func() string {
		req := httptest.NewRequest(http.MethodGet, "/api/auth/providers", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("providers status %d", rec.Code)
		}
		return rec.Body.String()
	}
	t.Setenv("WS_LOCAL_LOGIN", "")
	if body := get(); strings.Contains(body, `"local"`) {
		t.Fatalf("local login listed while disabled: %s", body)
	}
	t.Setenv("WS_LOCAL_LOGIN", "1")
	if body := get(); !strings.Contains(body, `"local"`) {
		t.Fatalf("local login missing while WS_LOCAL_LOGIN=1: %s", body)
	}
}
