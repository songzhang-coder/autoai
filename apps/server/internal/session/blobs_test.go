package session

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/auth"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/testdb"
)

func TestBlobStorePutTake(t *testing.T) {
	s := newBlobStore(t.TempDir())
	item, err := s.put("sid-1", "user-a", "notes.txt", strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if item.bytes != 5 || item.name != "notes.txt" || !isBlobID(item.id) {
		t.Fatalf("meta %+v", item)
	}
	if _, err := s.take(item.id, "sid-other", "user-a"); err == nil {
		t.Fatal("other session took blob")
	}
	got, err := s.take(item.id, "sid-1", "user-a")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(got.path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "hello" {
		t.Fatalf("body %q", raw)
	}
	s.removeFile(got)
	if _, err := s.take(item.id, "sid-1", "user-a"); err == nil {
		t.Fatal("consumed blob still present")
	}
}

func TestBlobOverLimit(t *testing.T) {
	if blobOverLimit(0, 0) || blobOverLimit(blobMaxBytes, blobMaxBytes) {
		t.Fatal("512MB still accepted")
	}
	if !blobOverLimit(blobMaxBytes+1<<20+1, 0) {
		t.Fatal("content-length over limit")
	}
	if !blobOverLimit(0, blobMaxBytes+1) {
		t.Fatal("part size over limit")
	}
}

func TestBlobStoreExpire(t *testing.T) {
	s := newBlobStore(t.TempDir())
	item, err := s.put("sid-1", "user-a", "a.bin", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.items[item.id].expire = time.Now().Add(-time.Second)
	s.mu.Unlock()
	if _, err := s.take(item.id, "sid-1", "user-a"); err == nil {
		t.Fatal("expired blob still readable")
	}
}

type blobRuntime struct {
	app.RuntimeManager
	session string
	user    string
}

func (r blobRuntime) ChannelAdapterPlugin(string) (string, bool) { return "", false }

func (r blobRuntime) SessionContext(sessionID string) (app.SessionAttachResult, bool) {
	if sessionID != r.session {
		return app.SessionAttachResult{}, false
	}
	return app.SessionAttachResult{SessionID: sessionID, UserID: r.user}, true
}

type blobTerminal struct{}

func (blobTerminal) TerminalPlace(_, _ string) (desktop.TerminalPlace, error) {
	return desktop.TerminalPlace{OS: "linux", WorkspaceRoot: "/home/autoai"}, nil
}

func TestSessionBlobsHTTP(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	const sid = "blob-alice-session"
	if err := st.EnsureSessionOverrideEnv(ctx, "blob-alice", sid); err != nil {
		t.Fatal(err)
	}
	mod := NewModule(kernel.New(st, st, blobTerminal{}, config.Model{}))
	mod.blobs = newBlobStore(t.TempDir())
	appCtx := &app.AppContext{Store: st, Runtime: blobRuntime{session: sid, user: "blob-alice"}}
	if err := mod.Init(appCtx); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := mod.RegisterRoutes(mux); err != nil {
		t.Fatal(err)
	}
	alice := &http.Cookie{Name: "ws_auth", Value: auth.CreateWebSessionWithProvider("blob-alice", "")}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, "hello-blob"); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	post := httptest.NewRequest(http.MethodPost, "/api/session/blobs?sessionId="+sid, &body)
	post.Header.Set("Content-Type", mw.FormDataContentType())
	post.AddCookie(alice)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, post)
	if rr.Code != http.StatusCreated {
		t.Fatalf("post status=%d body=%s", rr.Code, rr.Body.String())
	}
	var env struct {
		Data struct {
			ID    string `json:"id"`
			Bytes int64  `json:"bytes"`
			Name  string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if !isBlobID(env.Data.ID) || env.Data.Bytes != 10 || env.Data.Name != "notes.txt" {
		t.Fatalf("created %+v", env.Data)
	}

	get := httptest.NewRequest(http.MethodGet, "/api/session/blobs/"+env.Data.ID+"?sessionId="+sid, nil)
	get.Header.Set("X-AutoAI-Session-Id", sid)
	gr := httptest.NewRecorder()
	mux.ServeHTTP(gr, get)
	if gr.Code != http.StatusOK || gr.Body.String() != "hello-blob" {
		t.Fatalf("get status=%d body=%s", gr.Code, gr.Body.String())
	}

	againReq := httptest.NewRequest(http.MethodGet, "/api/session/blobs/"+env.Data.ID+"?sessionId="+sid, nil)
	againReq.Header.Set("X-AutoAI-Session-Id", sid)
	again := httptest.NewRecorder()
	mux.ServeHTTP(again, againReq)
	if again.Code == http.StatusOK {
		t.Fatal("second get still has body")
	}

	bob := httptest.NewRequest(http.MethodPost, "/api/session/blobs?sessionId="+sid, strings.NewReader(""))
	bob.AddCookie(&http.Cookie{Name: "ws_auth", Value: auth.CreateWebSessionWithProvider("blob-bob", "")})
	br := httptest.NewRecorder()
	mux.ServeHTTP(br, bob)
	if br.Code != http.StatusNotFound {
		t.Fatalf("bob post status=%d body=%s", br.Code, br.Body.String())
	}
}
