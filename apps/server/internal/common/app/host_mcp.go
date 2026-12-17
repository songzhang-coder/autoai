package app

import (
	"strings"

	"autoai/agent/internal/agentloop/mcp"
	"autoai/agent/internal/agentloop/plugins"
)

const (
	// HostMCPServerName 是会话级平台 MCP 在 Cursor/Codex/agentloop mcpServers 里的名字。
	HostMCPServerName = plugins.HostMCPServerName
	// HostMCPPath 是平台 MCP 的 HTTP 路径。
	HostMCPPath = plugins.HostMCPPath
	// ComputerMCPPath 是平台 Computer* 工具 MCP 的 HTTP 路径。
	ComputerMCPPath = plugins.ComputerMCPPath
	// SessionMCPPath 是平台跨会话工具 MCP 的 HTTP 路径。
	SessionMCPPath = plugins.SessionMCPPath
)

// PlatformMCP 标识网关提供的平台 MCP：host / computer / session。
type PlatformMCP string

const (
	PlatformMCPHost     PlatformMCP = "host"
	PlatformMCPComputer PlatformMCP = "computer"
	PlatformMCPSession  PlatformMCP = "session"
)

// HostMCPURL 把网关 origin 拼成 Host MCP 地址。
func HostMCPURL(origin string) string {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	if origin == "" {
		return ""
	}
	return origin + HostMCPPath
}

func platformMCPHeaders(env map[string]string) map[string]string {
	return map[string]string{
		"X-AutoAI-Session-Id": strings.TrimSpace(env["AUTOAI_SESSION_ID"]),
	}
}

// HostMCPServer 由进程环境生成平台 autoai-host MCP 的连接配置：AUTOAI_HTTP_ORIGIN + /api/mcp/host，
// 走明文 HTTP 口，请求头带本会话 id。
func HostMCPServer(env map[string]string) mcp.ServerConfig {
	return mcp.ServerConfig{
		Name:    HostMCPServerName,
		Type:    "http",
		URL:     HostMCPURL(env["AUTOAI_HTTP_ORIGIN"]),
		Headers: platformMCPHeaders(env),
	}
}

// HostToolInfo 是 Host 页签工具的 MCP/目录描述。
type HostToolInfo struct {
	Name        string
	Description string
	InputSchema map[string]any
	ReadOnly    bool
}

// HostToolImage 是页签动作返回的截图。
type HostToolImage struct {
	MIME   string
	Base64 string
}

// HostToolCallResult 是 CallHostTool 的结果。
type HostToolCallResult struct {
	Content string
	IsError bool
	Images  []HostToolImage
}
