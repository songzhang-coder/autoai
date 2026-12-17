package tools

import (
	"testing"

	"autoai/agent/internal/agentloop/mcp"
)

func TestToolNameAliases(t *testing.T) {
	t.Parallel()
	emit := NewMCPTool(mcp.Tool{Server: "autoai-host", Name: "Emit"}, true)
	view := NewMCPTool(mcp.Tool{Server: "autoai-session", Name: "ViewSession"}, false)
	list := []Tool{emit, view}
	if Find(list, "Emit") == nil || Find(list, "mcp__autoai-host__Emit") == nil {
		t.Fatal("Emit aliases")
	}
	if Find(list, "mcp__autoai-session__ViewSession") == nil || Find(list, "mcp__session__ViewSession") == nil {
		t.Fatal("session aliases")
	}
	if Find(list, "missing") != nil {
		t.Fatal("unknown")
	}
}

func TestMCPToolNameAndReadOnly(t *testing.T) {
	t.Parallel()
	if got := MCPToolName("inbox", "search"); got != "mcp__inbox__search" {
		t.Fatalf("name=%q", got)
	}
	write := NewMCPTool(mcp.Tool{Server: "inbox", Name: "write_doc", Description: "w"}, false)
	if write.Name() != "mcp__inbox__write_doc" {
		t.Fatalf("name=%q", write.Name())
	}
	if write.ReadOnly() {
		t.Fatal("MCP write tool must not default to read-only")
	}
	read := NewMCPTool(mcp.Tool{Server: "inbox", Name: "get", Description: "r", ReadOnly: true}, false)
	if !read.ReadOnly() {
		t.Fatal("readOnlyHint=true")
	}
}
