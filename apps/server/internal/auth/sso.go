package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"autoai/agent/internal/common/httpx"
)

// 企业 SSO = 通用 OIDC Authorization Code + PKCE（任意兼容 IdP：Okta、Keycloak、Azure AD…）。

type oidcEndpoints struct {
	Auth     string
	Token    string
	UserInfo string
}

var (
	oidcDiscMu    sync.Mutex
	oidcDiscCache oidcEndpoints
	oidcDiscAt    time.Time
)

func ssoConfigured() bool {
	if strings.TrimSpace(os.Getenv("SSO_OIDC_CLIENT_ID")) == "" ||
		strings.TrimSpace(os.Getenv("SSO_OIDC_CLIENT_SECRET")) == "" {
		return false
	}
	if strings.TrimSpace(os.Getenv("SSO_OIDC_ISSUER")) != "" {
		return true
	}
	return strings.TrimSpace(os.Getenv("SSO_OIDC_AUTH_URL")) != "" &&
		strings.TrimSpace(os.Getenv("SSO_OIDC_TOKEN_URL")) != "" &&
		strings.TrimSpace(os.Getenv("SSO_OIDC_USERINFO_URL")) != ""
}

func ssoOIDCClientID() string {
	return strings.TrimSpace(os.Getenv("SSO_OIDC_CLIENT_ID"))
}

func ssoOIDCClientSecret() string {
	return strings.TrimSpace(os.Getenv("SSO_OIDC_CLIENT_SECRET"))
}

func ssoOIDCScopes() string {
	return firstNonEmpty(strings.TrimSpace(os.Getenv("SSO_OIDC_SCOPES")), "openid email profile")
}

func ssoRedirectURL(r *http.Request) string {
	if raw := strings.TrimSpace(os.Getenv("SSO_OIDC_REDIRECT_URL")); raw != "" {
		return raw
	}
	return PublicOrigin(r) + "/api/auth/sso/callback"
}

func resolveOIDCEndpoints() (oidcEndpoints, error) {
	authURL := strings.TrimSpace(os.Getenv("SSO_OIDC_AUTH_URL"))
	tokenURL := strings.TrimSpace(os.Getenv("SSO_OIDC_TOKEN_URL"))
	userURL := strings.TrimSpace(os.Getenv("SSO_OIDC_USERINFO_URL"))
	if authURL != "" && tokenURL != "" && userURL != "" {
		return oidcEndpoints{Auth: authURL, Token: tokenURL, UserInfo: userURL}, nil
	}
	issuer := strings.TrimRight(strings.TrimSpace(os.Getenv("SSO_OIDC_ISSUER")), "/")
	if issuer == "" {
		return oidcEndpoints{}, errors.New("未配置 SSO_OIDC_ISSUER 或 AUTH/TOKEN/USERINFO URL")
	}
	oidcDiscMu.Lock()
	defer oidcDiscMu.Unlock()
	if oidcDiscCache.Auth != "" && time.Since(oidcDiscAt) < time.Hour {
		return oidcDiscCache, nil
	}
	discURL := issuer + "/.well-known/openid-configuration"
	client := &http.Client{Timeout: 15 * time.Second}
	res, err := client.Get(discURL)
	if err != nil {
		return oidcEndpoints{}, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return oidcEndpoints{}, errors.New("OIDC discovery failed: " + res.Status)
	}
	var doc struct {
		AuthorizationEndpoint string `json:"authorization_endpoint"`
		TokenEndpoint         string `json:"token_endpoint"`
		UserinfoEndpoint      string `json:"userinfo_endpoint"`
	}
	if err := json.NewDecoder(res.Body).Decode(&doc); err != nil {
		return oidcEndpoints{}, err
	}
	if doc.AuthorizationEndpoint == "" || doc.TokenEndpoint == "" || doc.UserinfoEndpoint == "" {
		return oidcEndpoints{}, errors.New("OIDC discovery missing endpoints")
	}
	oidcDiscCache = oidcEndpoints{
		Auth:     doc.AuthorizationEndpoint,
		Token:    doc.TokenEndpoint,
		UserInfo: doc.UserinfoEndpoint,
	}
	oidcDiscAt = time.Now()
	return oidcDiscCache, nil
}

func (m *Module) handleSSOStart(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet) {
		return
	}
	if !ssoConfigured() {
		httpx.Error(w, http.StatusServiceUnavailable, errString("企业 SSO 未配置（SSO_OIDC_CLIENT_ID / SECRET + ISSUER 或端点 URL）"))
		return
	}
	eps, err := resolveOIDCEndpoints()
	if err != nil {
		httpx.Error(w, http.StatusServiceUnavailable, err)
		return
	}
	verifier, challenge := generatePKCE()
	state := putOAuthState(oauthState{
		Provider:     ProviderSSO,
		Redirect:     strings.TrimSpace(r.URL.Query().Get("redirect")),
		DeviceID:     strings.TrimSpace(r.URL.Query().Get("device")),
		CodeVerifier: verifier,
	})
	setOAuthStateCookie(w, state)
	q := url.Values{}
	q.Set("client_id", ssoOIDCClientID())
	q.Set("redirect_uri", ssoRedirectURL(r))
	q.Set("response_type", "code")
	q.Set("scope", ssoOIDCScopes())
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	http.Redirect(w, r, eps.Auth+"?"+q.Encode(), http.StatusFound)
}

func (m *Module) handleSSOCallback(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet) {
		return
	}
	if errMsg := strings.TrimSpace(r.URL.Query().Get("error")); errMsg != "" {
		desc := strings.TrimSpace(r.URL.Query().Get("error_description"))
		msg := "企业 SSO 登录已取消"
		if desc != "" {
			msg = desc
		}
		redirectLoginError(w, r, msg, "")
		return
	}
	stateToken := firstNonEmpty(r.URL.Query().Get("state"), readOAuthStateCookie(r))
	item, ok := takeOAuthState(stateToken)
	clearOAuthStateCookie(w)
	if !ok || item.Provider != ProviderSSO {
		redirectLoginError(w, r, "登录状态已过期，请重试", "")
		return
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if code == "" {
		redirectLoginError(w, r, "企业 SSO 未返回授权码", item.DeviceID)
		return
	}
	accessToken, err := exchangeOIDCCode(r, code, item.CodeVerifier)
	if err != nil {
		redirectLoginError(w, r, "企业 SSO 换票失败", item.DeviceID)
		return
	}
	profile, err := fetchOIDCUserInfo(r, accessToken)
	if err != nil {
		redirectLoginError(w, r, "读取企业账号失败", item.DeviceID)
		return
	}
	display := firstNonEmpty(profile.Name, profile.PreferredUsername, profile.Email, profile.Sub)
	user, created, err := UpsertIdentity(r.Context(), m.store(), ProviderSSO, profile.Sub, profile.Email, display, profile.Picture)
	if err != nil {
		redirectLoginError(w, r, err.Error(), item.DeviceID)
		return
	}
	m.finishBrowserLogin(w, r, user, created, item.DeviceID, item.Redirect)
}

type oidcUserInfo struct {
	Sub               string `json:"sub"`
	Email             string `json:"email"`
	Name              string `json:"name"`
	PreferredUsername string `json:"preferred_username"`
	Picture           string `json:"picture"`
}

func exchangeOIDCCode(r *http.Request, code, verifier string) (string, error) {
	eps, err := resolveOIDCEndpoints()
	if err != nil {
		return "", err
	}
	form := url.Values{}
	form.Set("code", code)
	form.Set("client_id", ssoOIDCClientID())
	form.Set("client_secret", ssoOIDCClientSecret())
	form.Set("redirect_uri", ssoRedirectURL(r))
	form.Set("grant_type", "authorization_code")
	if verifier != "" {
		form.Set("code_verifier", verifier)
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, eps.Token, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("content-type", "application/x-www-form-urlencoded")
	client := &http.Client{Timeout: 15 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", errors.New("oidc token exchange failed")
	}
	var body struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return "", err
	}
	if strings.TrimSpace(body.AccessToken) == "" {
		return "", errors.New("oidc access_token missing")
	}
	return body.AccessToken, nil
}

func fetchOIDCUserInfo(r *http.Request, accessToken string) (oidcUserInfo, error) {
	eps, err := resolveOIDCEndpoints()
	if err != nil {
		return oidcUserInfo{}, err
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, eps.UserInfo, nil)
	if err != nil {
		return oidcUserInfo{}, err
	}
	req.Header.Set("authorization", "Bearer "+accessToken)
	client := &http.Client{Timeout: 15 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return oidcUserInfo{}, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return oidcUserInfo{}, errors.New("oidc userinfo failed")
	}
	var profile oidcUserInfo
	if err := json.NewDecoder(res.Body).Decode(&profile); err != nil {
		return oidcUserInfo{}, err
	}
	profile.Email = NormalizeEmail(profile.Email)
	if strings.TrimSpace(profile.Sub) == "" {
		return oidcUserInfo{}, errors.New("oidc subject missing")
	}
	return profile, nil
}

func redirectLoginError(w http.ResponseWriter, r *http.Request, message, deviceID string) {
	next := "/login?error=" + url.QueryEscape(strings.TrimSpace(message))
	if strings.TrimSpace(deviceID) != "" {
		next += "&device=" + url.QueryEscape(deviceID)
	}
	http.Redirect(w, r, next, http.StatusFound)
}

func (m *Module) finishBrowserLogin(w http.ResponseWriter, r *http.Request, user User, created bool, deviceID, redirect string) {
	token := CreateWebSessionWithProvider(user.ID, user.Provider)
	SetWsAuthCookie(w, token)
	if m.onUserReady != nil {
		go m.onUserReady(user.ID, created)
	}
	if strings.TrimSpace(deviceID) != "" {
		_ = CompleteDesktopLogin(deviceID, token, user.ID)
		writeDesktopAuthReturn(w, deviceID)
		return
	}
	next := "/"
	if isSafeAppReturnPath(redirect) {
		next = redirect
	}
	writeBrowserLoginContinue(w, next)
}
