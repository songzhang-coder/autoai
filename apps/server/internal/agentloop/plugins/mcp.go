package plugins

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"autoai/agent/internal/agentloop/mcp"
)

// loadMCP 读清单 mcpServers 指向的 .mcp.json：每个 server 须是带 url 的远程 server（type 为 http 或 sse）。
func loadMCP(m Manifest, files Files) ([]mcp.ServerConfig, error) {
	if strings.TrimSpace(m.MCPServers) == "" {
		return nil, nil
	}
	rel, err := relPath(m.MCPServers)
	if err != nil {
		return nil, fmt.Errorf("mcpServers: %w", err)
	}
	raw, ok := files[rel]
	if !ok {
		return nil, fmt.Errorf("缺少 %s", rel)
	}
	var doc struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("解析 .mcp.json: %w", err)
	}
	out := make([]mcp.ServerConfig, 0, len(doc.MCPServers))
	for name, row := range doc.MCPServers {
		cfg := mcp.ServerConfigFromMap(name, row)
		if cfg.Type != "http" && cfg.Type != "sse" || strings.TrimSpace(cfg.URL) == "" {
			return nil, fmt.Errorf(".mcp.json 的 server %s 须是远程 server：type 为 http 或 sse，并写 url", name)
		}
		out = append(out, cfg)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// DiscoverMCP 各插件 .mcp.json 里的远程 MCP server，按 server 名排序；值里的 ${VAR} 由运行时适配器按 Agent 进程环境展开。
func DiscoverMCP(pkgs []Package) []mcp.ServerConfig {
	var out []mcp.ServerConfig
	for _, pkg := range pkgs {
		out = append(out, pkg.MCP...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
