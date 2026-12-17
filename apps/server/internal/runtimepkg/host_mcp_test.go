package runtimepkg

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"autoai/agent/internal/common/app"
)

func TestHostMCPRequiresSession(t *testing.T) {
	m := newTestModule(nil)
	m.ctx = &app.AppContext{Runtime: &runtimeStub{sessionID: "sess-1", userID: "alice"}}
	req := httptest.NewRequest(http.MethodPost, app.HostMCPPath, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	rr := httptest.NewRecorder()
	m.handleHostMCP(rr, req, app.PlatformMCPHost)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestHostMCPRejectsUnknownSession(t *testing.T) {
	m := newTestModule(nil)
	m.ctx = &app.AppContext{Runtime: &runtimeStub{sessionID: "sess-1", userID: "alice"}}
	req := httptest.NewRequest(http.MethodPost, app.HostMCPPath, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("X-AutoAI-Session-Id", "other")
	rr := httptest.NewRecorder()
	m.handleHostMCP(rr, req, app.PlatformMCPHost)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestHostMCPRejectsHTTPS(t *testing.T) {
	m := newTestModule(nil)
	m.ctx = &app.AppContext{Runtime: &runtimeStub{sessionID: "sess-1", userID: "alice"}}
	req := httptest.NewRequest(http.MethodPost, app.HostMCPPath, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("X-AutoAI-Session-Id", "sess-1")
	req.TLS = &tls.ConnectionState{}
	rr := httptest.NewRecorder()
	m.handleHostMCP(rr, req, app.PlatformMCPHost)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestHostMCPToolsListAndCall(t *testing.T) {
	rt := &runtimeStub{
		sessionID: "sess-1",
		userID:    "alice",
		hostTools: []app.HostToolInfo{{
			Name:        "Emit",
			Description: "broadcast an event",
			InputSchema: map[string]any{"type": "object"},
			ReadOnly:    true,
		}},
		hostCall: func(sessionID, name string, input map[string]any) (app.HostToolCallResult, error) {
			if sessionID != "sess-1" || name != "Emit" {
				t.Fatalf("call session=%s name=%s", sessionID, name)
			}
			if input["event"] != "file.open" {
				t.Fatalf("input=%v", input)
			}
			return app.HostToolCallResult{Content: `{"tabKey":"t1"}`}, nil
		},
	}
	m := newTestModule(nil)
	m.ctx = &app.AppContext{Runtime: rt}

	listReq := httptest.NewRequest(http.MethodPost, app.HostMCPPath, strings.NewReader(`{"jsonrpc":"2.0","id":"1","method":"tools/list"}`))
	listReq.Header.Set("X-AutoAI-Session-Id", "sess-1")
	listRR := httptest.NewRecorder()
	m.handleHostMCP(listRR, listReq, app.PlatformMCPHost)
	if listRR.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", listRR.Code, listRR.Body.String())
	}
	if !strings.Contains(listRR.Body.String(), "Emit") {
		t.Fatalf("list body=%s", listRR.Body.String())
	}

	callReq := httptest.NewRequest(http.MethodPost, app.HostMCPPath, strings.NewReader(
		`{"jsonrpc":"2.0","id":"2","method":"tools/call","params":{"name":"Emit","arguments":{"event":"file.open"}}}`))
	callReq.Header.Set("X-AutoAI-Session-Id", "sess-1")
	callRR := httptest.NewRecorder()
	m.handleHostMCP(callRR, callReq, app.PlatformMCPHost)
	if callRR.Code != http.StatusOK {
		t.Fatalf("call status=%d body=%s", callRR.Code, callRR.Body.String())
	}
	var msg map[string]any
	if err := json.Unmarshal(callRR.Body.Bytes(), &msg); err != nil {
		t.Fatal(err)
	}
	result, _ := msg["result"].(map[string]any)
	if result == nil {
		t.Fatalf("result=%v", msg)
	}
	if result["isError"] == true {
		t.Fatalf("isError=%v", result)
	}
}

func TestHostMCPPrefersJSONWhenAcceptIncludesEventStream(t *testing.T) {
	m := newTestModule(nil)
	m.ctx = &app.AppContext{Runtime: &runtimeStub{sessionID: "sess-1", userID: "alice"}}
	req := httptest.NewRequest(http.MethodPost, app.HostMCPPath, strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`))
	req.Header.Set("X-AutoAI-Session-Id", "sess-1")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rr := httptest.NewRecorder()
	m.handleHostMCP(rr, req, app.PlatformMCPHost)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	ct := rr.Header().Get("content-type")
	if !strings.Contains(ct, "application/json") {
		t.Fatalf("content-type=%s", ct)
	}
	if strings.Contains(ct, "event-stream") {
		t.Fatalf("should not use SSE when JSON is accepted: %s", ct)
	}
	if rr.Header().Get("Mcp-Session-Id") != "sess-1" {
		t.Fatalf("session header=%s", rr.Header().Get("Mcp-Session-Id"))
	}
	if !strings.Contains(rr.Body.String(), `"protocolVersion":"2025-11-25"`) && !strings.Contains(rr.Body.String(), `"protocolVersion": "2025-11-25"`) {
		t.Fatalf("body=%s", rr.Body.String())
	}
}

func TestHostMCPResourcesListEmpty(t *testing.T) {
	m := newTestModule(nil)
	m.ctx = &app.AppContext{Runtime: &runtimeStub{sessionID: "sess-1", userID: "alice"}}
	req := httptest.NewRequest(http.MethodPost, app.HostMCPPath, strings.NewReader(`{"jsonrpc":"2.0","id":"r","method":"resources/list"}`))
	req.Header.Set("X-AutoAI-Session-Id", "sess-1")
	rr := httptest.NewRecorder()
	m.handleHostMCP(rr, req, app.PlatformMCPHost)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"resources"`) {
		t.Fatalf("body=%s", rr.Body.String())
	}
}
