package plugins

const (
	// HostMCPServerName 平台 MCP（Emit）的 server 名。
	HostMCPServerName = "autoai-host"
	// HostMCPPath 平台 MCP 在网关上的 HTTP 路径。
	HostMCPPath = "/api/mcp/host"
	// ComputerMCPPath 远控工具 MCP（OpenUrl、Browser*、Computer*）的 HTTP 路径；插件在 .mcp.json 里声明接入。
	ComputerMCPPath = "/api/mcp/computer"
	// SessionMCPPath 跨会话工具 MCP（ListSessions / CreateSession / ViewSession / PromptSession / WakeSession）的 HTTP 路径；插件在 .mcp.json 里声明接入。
	SessionMCPPath = "/api/mcp/session"
)

// OpenURLTool 是 computer MCP 上的打开网页工具名（插件 .mcp.json 声明接入后可见）。
const OpenURLTool = "OpenUrl"

// EmitTool 是 autoai-host MCP 常驻的事件广播工具名。
const EmitTool = "Emit"

// ReplyTool 是 autoai-host MCP 对用户开口工具名（text/image/video/audio/file/form）。
const ReplyTool = "Reply"

// HostBrowserTools 与 OpenUrl 配套的页内操控工具（CDP），同属 computer MCP。
var HostBrowserTools = []string{"BrowserObserve", "BrowserAct", "BrowserClose"}
