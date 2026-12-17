package runtimepkg

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"autoai/agent/internal/auth"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/testdb"
)

func TestRequireUserAcceptsInternalSession(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	if err := st.EnsureSessionOverrideEnv(context.Background(), "alice", "sess-runner-auth"); err != nil {
		t.Fatal(err)
	}
	rt := &runtimeStub{sessionID: "sess-runner-auth", userID: "alice"}
	m := newTestModule(nil)
	m.ctx = &app.AppContext{Store: st, Runtime: rt}
	req := httptest.NewRequest(http.MethodGet, "/api/plugins/installed?terminal=docker", nil)
	req.Header.Set("X-AutoAI-Session-Id", "sess-runner-auth")
	rr := httptest.NewRecorder()
	user, ok := m.requireUser(rr, req)
	if !ok {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if user != "alice" {
		t.Fatalf("user=%q", user)
	}
}

func TestRequireUserRejectsUnknownSession(t *testing.T) {
	rt := &runtimeStub{sessionID: "sess-1", userID: "alice"}
	m := newTestModule(nil)
	m.ctx = &app.AppContext{Runtime: rt}
	req := httptest.NewRequest(http.MethodGet, "/api/plugins/installed?terminal=docker", nil)
	req.Header.Set("X-AutoAI-Session-Id", "other")
	rr := httptest.NewRecorder()
	if _, ok := m.requireUser(rr, req); ok {
		t.Fatal("expected reject")
	}
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestRequireUserFallsBackToCookie(t *testing.T) {
	token := auth.CreateWebSessionWithProvider("bob", "")
	m := newTestModule(nil)
	req := httptest.NewRequest(http.MethodGet, "/api/plugins/installed?terminal=docker", nil)
	req.AddCookie(&http.Cookie{Name: "ws_auth", Value: token})
	rr := httptest.NewRecorder()
	user, ok := m.requireUser(rr, req)
	if !ok {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if user != "bob" {
		t.Fatalf("user=%q", user)
	}
}
