package access

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"autoai/agent/internal/auth"
	"autoai/agent/internal/common/app"
)

type ownersStub map[string]string

func (o ownersStub) ResolveSessionOwnerUser(_ context.Context, sessionID string) (string, error) {
	owner, ok := o[sessionID]
	if !ok {
		return "", sql.ErrNoRows
	}
	return owner, nil
}

func TestSessionAuthorization(t *testing.T) {
	owners := ownersStub{"s-alice": "alice", "s-bob": "bob"}
	ctx := context.Background()
	alice := Principal{Kind: Web, UserID: "alice"}
	cases := []struct {
		name    string
		p       Principal
		session string
		want    error
	}{
		{"web owner", alice, "s-alice", nil},
		{"web other user's session is not found", alice, "s-bob", ErrSessionNotFound},
		{"web unknown session", alice, "s-none", ErrSessionNotFound},
		{"web empty session", alice, "", ErrSessionNotFound},
		{"runner own session", Principal{Kind: Runner, UserID: "alice", SessionID: "s-alice"}, "s-alice", nil},
		{"runner other session of same user", Principal{Kind: Runner, UserID: "alice", SessionID: "s-alice"}, "s-alice-2", ErrSessionNotFound},
		{"runner other user's session", Principal{Kind: Runner, UserID: "alice", SessionID: "s-alice"}, "s-bob", ErrSessionNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scope, err := Session(ctx, owners, tc.p, tc.session)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err=%v want %v", err, tc.want)
			}
			if err == nil && (scope.UserID != tc.p.UserID || scope.SessionID != tc.session) {
				t.Fatalf("scope=%+v", scope)
			}
		})
	}
}

func TestStatus(t *testing.T) {
	if Status(ErrSessionNotFound) != 404 || Status(ErrUnauthenticated) != 401 || Status(ErrForbidden) != 403 {
		t.Fatal("status mapping")
	}
}

type resolveRuntime struct {
	app.RuntimeManager
	session string
	user    string
}

func (r resolveRuntime) SessionContext(sessionID string) (app.SessionAttachResult, bool) {
	if sessionID != r.session {
		return app.SessionAttachResult{}, false
	}
	return app.SessionAttachResult{SessionID: sessionID, UserID: r.user}, true
}

func TestResolveInternalSession(t *testing.T) {
	ctx := &app.AppContext{Runtime: resolveRuntime{session: "s1", user: "alice"}}
	req := httptest.NewRequest(http.MethodGet, "/api/mcp/host", nil)
	req.Header.Set("X-AutoAI-Session-Id", "s1")
	p, err := Resolve(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != Runner || p.UserID != "alice" || p.SessionID != "s1" {
		t.Fatalf("principal=%+v", p)
	}
}

func TestResolveTLSUsesCookie(t *testing.T) {
	ctx := &app.AppContext{Runtime: resolveRuntime{session: "s1", user: "alice"}}
	req := httptest.NewRequest(http.MethodGet, "/api/sessions/replay?sessionId=s1", nil)
	req.Header.Set("X-AutoAI-Session-Id", "s1")
	req.TLS = &tls.ConnectionState{}
	if _, err := Resolve(ctx, req); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("https session header without cookie: err=%v", err)
	}
	req.AddCookie(&http.Cookie{Name: "ws_auth", Value: auth.CreateWebSessionWithProvider("bob", "")})
	p, err := Resolve(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != Web || p.UserID != "bob" {
		t.Fatalf("principal=%+v", p)
	}
}
