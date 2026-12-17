package channel

import (
	"testing"

	"autoai/agent/internal/agentloop/mcp"
)

func TestCursorMCPServersKeepsSession(t *testing.T) {
	plugin := []mcp.ServerConfig{
		{Name: "computer", Type: "http", URL: "http://gw/api/mcp/computer"},
		{Name: "session", Type: "http", URL: "http://gw/api/mcp/session"},
	}
	env := map[string]string{
		"AUTOAI_HTTP_ORIGIN": "http://gw",
		"AUTOAI_SESSION_ID":  "s1",
	}
	got := cursorMCPServers(plugin, env)
	names := map[string]bool{}
	for _, row := range got {
		names[row.Name] = true
	}
	if !names["autoai-host"] || !names["autoai-computer"] || !names["autoai-session"] {
		t.Fatalf("want host+computer+session, got %#v", got)
	}
}
