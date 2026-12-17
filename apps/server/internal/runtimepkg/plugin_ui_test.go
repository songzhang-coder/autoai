package runtimepkg

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPluginUITokenRoundTrip(t *testing.T) {
	m := &Module{uiKey: []byte(strings.Repeat("k", 32))}
	now := time.Now()
	claims := pluginUIClaims{Name: "files", Commit: testCommit, Exp: now.Add(time.Hour).Unix()}
	token := m.signPluginUI(claims)
	got, err := m.verifyPluginUI(token, now)
	if err != nil || got != claims {
		t.Fatalf("verify: %+v %v", got, err)
	}
	if _, err := m.verifyPluginUI(token, now.Add(2*time.Hour)); err == nil {
		t.Fatal("expired token accepted")
	}
	body, sig, _ := strings.Cut(token, ".")
	forged := (&Module{uiKey: []byte(strings.Repeat("x", 32))}).signPluginUI(pluginUIClaims{Name: "plugin", Commit: testCommit, Exp: claims.Exp})
	forgedBody, _, _ := strings.Cut(forged, ".")
	for _, bad := range []string{forged, forgedBody + "." + sig, body + ".", body, ""} {
		if _, err := m.verifyPluginUI(bad, now); err == nil {
			t.Fatalf("bad token accepted: %q", bad)
		}
	}
}

func TestLoadPluginUIKeyPersists(t *testing.T) {
	root := filepath.Join(t.TempDir(), "agents")
	first, err := loadPluginUIKey(root)
	if err != nil || len(first) != 32 {
		t.Fatalf("first: %v %d", err, len(first))
	}
	second, err := loadPluginUIKey(root)
	if err != nil || string(first) != string(second) {
		t.Fatalf("key must persist across restarts: %v", err)
	}
	if _, err := loadPluginUIKey(""); err == nil {
		t.Fatal("empty root accepted")
	}
}

func TestPluginUIHandlerRejectsBadRequests(t *testing.T) {
	m := &Module{uiKey: []byte(strings.Repeat("k", 32))}
	h := m.pluginUIHandler()
	expired := m.signPluginUI(pluginUIClaims{Name: "b", Commit: testCommit, Exp: time.Now().Add(-time.Minute).Unix()})
	cases := map[string]int{
		"/api/plugins/store":               http.StatusNotFound,
		"/v/":                              http.StatusNotFound,
		"/v/" + expired:                    http.StatusNotFound,
		"/v/" + expired + "/ui/index.html": http.StatusForbidden,
		"/v/garbage/ui/index.html":         http.StatusForbidden,
	}
	for path, want := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Fatalf("%s: got %d want %d", path, rec.Code, want)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v/x/y", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("post: %d", rec.Code)
	}
}
