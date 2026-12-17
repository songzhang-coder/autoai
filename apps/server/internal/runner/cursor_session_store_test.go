package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"autoai/agent/internal/agentloop/mcp"
)

func TestCursorACPSessionStoreRoundTrip(t *testing.T) {
	root := t.TempDir()
	sid := "e2581725-44d7-4613-9b7c-2abe834a3a75"
	if got := LoadCursorACPSessionID(root, sid); got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
	if err := SaveCursorACPSessionID(root, sid, "cursor-acp-1", "/tmp/cwd", "mcp-fp-1", "rules-fp-1"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "cursor-sessions", sid+".json")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if got := LoadCursorACPSessionID(root, sid); got != "cursor-acp-1" {
		t.Fatalf("got %q", got)
	}
	if got := LoadCursorACPSessionCwd(root, sid); got != "/tmp/cwd" {
		t.Fatalf("cwd=%q", got)
	}
	if got := LoadCursorACPMCPFingerprint(root, sid); got != "mcp-fp-1" {
		t.Fatalf("mcpFingerprint=%q", got)
	}
	if got := LoadCursorACPRulesFingerprint(root, sid); got != "rules-fp-1" {
		t.Fatalf("rulesFingerprint=%q", got)
	}
	ClearCursorACPSessionID(root, sid)
	if got := LoadCursorACPSessionID(root, sid); got != "" {
		t.Fatalf("expected cleared, got %q", got)
	}
}

func TestCursorACPSessionStoreRejectsUnsafeID(t *testing.T) {
	root := t.TempDir()
	if err := SaveCursorACPSessionID(root, "../evil", "x", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "cursor-sessions")); !os.IsNotExist(err) {
		t.Fatalf("should not create store for unsafe id, err=%v", err)
	}
	if got := LoadCursorACPSessionID(root, "a/b"); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestCursorCapsFromEvents(t *testing.T) {
	caps := cursorCapsFromEvents([]Event{{
		Type: "acp.response",
		Data: map[string]any{
			"agentCapabilities": map[string]any{
				"loadSession": true,
				"sessionCapabilities": map[string]any{
					"resume": map[string]any{},
				},
			},
		},
	}})
	if !caps.loadSession || !caps.resume {
		t.Fatalf("caps=%+v", caps)
	}
}

func TestCursorCapsFromEventsMCPHTTP(t *testing.T) {
	caps := cursorCapsFromEvents([]Event{{
		Type: "acp.response",
		Data: map[string]any{
			"agentCapabilities": map[string]any{
				"mcpCapabilities": map[string]any{"http": true},
			},
		},
	}})
	if !caps.mcpHTTP {
		t.Fatal("expected mcp HTTP capability")
	}
}

func TestACPMCPServers(t *testing.T) {
	got := acpMCPServers([]mcp.ServerConfig{
		{Name: "autoai-host", Type: "http", URL: "http://gw/api/mcp/host", Headers: map[string]string{"X-B": "2", "X-A": "1"}},
		{Name: "autoai-computer", Type: "http", URL: "http://gw/api/mcp/computer"},
	})
	raw, _ := json.Marshal(got)
	want := `[{"headers":[{"name":"X-A","value":"1"},{"name":"X-B","value":"2"}],"name":"autoai-host","type":"http","url":"http://gw/api/mcp/host"},` +
		`{"headers":[],"name":"autoai-computer","type":"http","url":"http://gw/api/mcp/computer"}]`
	if string(raw) != want {
		t.Fatalf("got %s", raw)
	}
}

func TestMCPServersFingerprintStable(t *testing.T) {
	a := MCPServersFingerprint([]mcp.ServerConfig{
		{Name: "autoai-session", URL: "http://gw/api/mcp/session"},
		{Name: "autoai-host", URL: "http://gw/api/mcp/host"},
	})
	b := MCPServersFingerprint([]mcp.ServerConfig{
		{Name: "autoai-host", URL: "http://gw/api/mcp/host"},
		{Name: "autoai-session", URL: "http://gw/api/mcp/session"},
	})
	if a == "" || a != b {
		t.Fatalf("fingerprint unstable: %q vs %q", a, b)
	}
	c := MCPServersFingerprint([]mcp.ServerConfig{
		{Name: "autoai-host", URL: "http://gw/api/mcp/host"},
	})
	if a == c {
		t.Fatal("adding autoai-session must change fingerprint")
	}
}
