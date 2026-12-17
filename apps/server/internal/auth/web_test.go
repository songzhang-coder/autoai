package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"autoai/agent/internal/common/app"
)

func TestResolveWebUserRequiresCookie(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/tasks", nil)
	if _, err := ResolveWebUser(req); err == nil {
		t.Fatal("expected error without cookie")
	}
}

func TestResolveWebUserWithSession(t *testing.T) {
	token := CreateWebSessionWithProvider("bob", "")
	req := httptest.NewRequest(http.MethodGet, "/api/tasks", nil)
	req.AddCookie(&http.Cookie{Name: wsAuthCookieName, Value: token})
	user, err := ResolveWebUser(req)
	if err != nil {
		t.Fatalf("ResolveWebUser: %v", err)
	}
	if user != "bob" {
		t.Fatalf("user = %q", user)
	}
}

func TestRequireMatchingQueryUserID(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/tasks?userId=bob", nil)
	if err := RequireMatchingQueryUserID(req, "bob"); err != nil {
		t.Fatalf("matching user: %v", err)
	}
	if err := RequireMatchingQueryUserID(req, "alice"); err == nil {
		t.Fatal("expected mismatch error")
	}
	req2 := httptest.NewRequest(http.MethodGet, "/api/tasks", nil)
	if err := RequireMatchingQueryUserID(req2, "bob"); err != nil {
		t.Fatalf("empty query should pass: %v", err)
	}
}

func TestNormalizeWorkspaceUserIDRejectsInvalid(t *testing.T) {
	if _, err := app.NormalizeWorkspaceUserID("../evil"); err == nil {
		t.Fatal("expected invalid userId error")
	}
}
