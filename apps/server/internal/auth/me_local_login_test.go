package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebMeReportsLocalLoginFlag(t *testing.T) {
	var buf bytes.Buffer
	m, appCtx, _ := newAuthTestContext(t, &buf)
	t.Setenv("WS_LOCAL_LOGIN", "1")
	if err := m.Init(appCtx); err != nil {
		t.Fatalf("init: %v", err)
	}
	mux := http.NewServeMux()
	if err := m.RegisterRoutes(mux); err != nil {
		t.Fatalf("register routes: %v", err)
	}

	getMe := func(cookie string) (int, map[string]any, string) {
		req := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: wsAuthCookieName, Value: cookie})
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body, rec.Body.String()
	}

	// Unauthenticated → 401.
	if code, _, _ := getMe(""); code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /api/auth/me = %d", code)
	}

	// Local-dev session while WS_LOCAL_LOGIN=1 → localLogin=true, user=local.
	code, body, raw := getMe("local-dev")
	if code != http.StatusOK {
		t.Fatalf("/api/auth/me = %d body=%s", code, raw)
	}
	data, _ := body["data"].(map[string]any)
	if data == nil {
		t.Fatalf("missing data envelope: %s", raw)
	}
	if ll, ok := data["localLogin"].(bool); !ok || !ll {
		t.Fatalf("localLogin=true expected while WS_LOCAL_LOGIN=1, got %v", data["localLogin"])
	}
	user, _ := data["user"].(map[string]any)
	if user == nil || user["id"] != "local" {
		t.Fatalf("user=%v", user)
	}
	// Only the boolean flag is exposed — no env var names or other configuration.
	if strings.Contains(raw, "WS_LOCAL_LOGIN") {
		t.Fatalf("/api/auth/me must not expose env var names: %s", raw)
	}

	// Runtime state: turning WS_LOCAL_LOGIN off flips localLogin to false for the same session.
	t.Setenv("WS_LOCAL_LOGIN", "")
	code, body, raw = getMe("local-dev")
	if code != http.StatusOK {
		t.Fatalf("/api/auth/me (disabled) = %d body=%s", code, raw)
	}
	data, _ = body["data"].(map[string]any)
	if ll, ok := data["localLogin"].(bool); !ok || ll {
		t.Fatalf("localLogin=false expected while WS_LOCAL_LOGIN disabled, got %v", data["localLogin"])
	}

	if LocalLoginEnabled() {
		t.Fatal("LocalLoginEnabled must report disabled")
	}
	t.Setenv("WS_LOCAL_LOGIN", "1")
	if !LocalLoginEnabled() {
		t.Fatal("LocalLoginEnabled must report enabled")
	}
}
