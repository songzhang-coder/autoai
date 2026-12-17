package plugins

import (
	"strings"
	"testing"
)

func TestLoadMCPKeepsEnvPlaceholders(t *testing.T) {
	files := Files{".mcp.json": []byte(`{"mcpServers": {"demo": {"type": "http", "url": "${DEMO_MCP_URL}"}}}`)}
	cfgs, err := loadMCP(Manifest{Name: "demo", MCPServers: "./.mcp.json"}, files)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfgs) != 1 || cfgs[0].URL != "${DEMO_MCP_URL}" {
		t.Fatalf("cfgs=%+v, want placeholder kept for the runtime adapter", cfgs)
	}
	if got := DiscoverMCP([]Package{{Name: "demo", MCP: cfgs}}); len(got) != 1 || got[0].Name != "demo" {
		t.Fatalf("discover=%+v", got)
	}
}

func TestLoadMCPRejectsNonRemoteServer(t *testing.T) {
	files := Files{".mcp.json": []byte(`{"mcpServers": {"local": {"command": "echo"}}}`)}
	_, err := loadMCP(Manifest{Name: "demo", MCPServers: "./.mcp.json"}, files)
	if err == nil || !strings.Contains(err.Error(), "local") {
		t.Fatalf("err=%v", err)
	}
}

func TestLoadMCPReadsOnlyDeclaredFile(t *testing.T) {
	files := Files{".mcp.json": []byte(`{"mcpServers": {"demo": {"type": "http", "url": "https://x"}}}`)}
	cfgs, err := loadMCP(Manifest{Name: "demo"}, files)
	if err != nil || len(cfgs) != 0 {
		t.Fatalf("undeclared .mcp.json must not load: cfgs=%+v err=%v", cfgs, err)
	}
}
