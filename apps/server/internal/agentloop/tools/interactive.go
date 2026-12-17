package tools

import (
	"context"
	"strings"

	"autoai/agent/internal/agentloop/mcp"
)

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

type skillTool struct{}

func (skillTool) Name() string { return "Skill" }
func (skillTool) Description() string {
	return "Load a skill's instructions by name and follow them for the current request. " +
		"Skills available in this session are listed in the system prompt; pass args for skills that take parameters."
}
func (skillTool) InputSchema() map[string]any {
	return objectSchema(map[string]any{
		"skill": map[string]any{"type": "string", "description": "Skill name from the available skills list"},
		"args":  map[string]any{"type": "string", "description": "Arguments appended to the skill instructions, e.g. a file path or target name"},
	}, []string{})
}
func (skillTool) ConcurrencySafe() bool { return true }
func (skillTool) ReadOnly() bool        { return true }

func (skillTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	name := stringInput(input, "skill")
	if name == "" {
		return Result{Content: "skill name is required", IsError: true}
	}
	loaded, err := LoadSkill(ctx, tc.Desktop, tc.Skills, name)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	return Result{Content: truncateResult(FormatSkillPrompt(loaded, stringInput(input, "args")))}
}

type mcpTool struct {
	remote mcp.Tool
	bare   bool
}

// Name 平台 autoai-host 的工具以裸名暴露（与内置工具同名空间）；插件 .mcp.json 的工具用 mcp__<server>__<tool>。
func (t mcpTool) Name() string {
	if t.bare {
		return strings.TrimSpace(t.remote.Name)
	}
	return MCPToolName(t.remote.Server, t.remote.Name)
}
func (t mcpTool) Description() string { return t.remote.Description }
func (t mcpTool) InputSchema() map[string]any {
	if t.remote.InputSchema != nil {
		return t.remote.InputSchema
	}
	return objectSchema(map[string]any{}, nil)
}
func (t mcpTool) ConcurrencySafe() bool { return !t.bare }
func (t mcpTool) ReadOnly() bool        { return t.remote.ReadOnly }

// Call 调用远端 MCP 工具：文本截断后作为结果，图片块原样透传给模型，isError 映射为工具错误。
func (t mcpTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	_ = tc
	if t.remote.Call == nil {
		return Result{Content: "mcp tool is not connected", IsError: true}
	}
	out, err := t.remote.Call(ctx, input)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	res := Result{Content: truncateResult(out.Text), IsError: out.IsError}
	for _, img := range out.Images {
		res.Images = append(res.Images, ImageBlob{MIME: img.MIME, Base64: img.Base64})
	}
	return res
}

// MCPToolName 对齐现网 TS：mcp__<server>__<tool>。
func MCPToolName(server, name string) string {
	server = strings.TrimSpace(server)
	name = strings.TrimSpace(name)
	if server == "" {
		return name
	}
	return "mcp__" + server + "__" + name
}

// ToolNameAliases 模型可能用的旧名 / Cursor 名，解析到当前工具表。
// 例：mcp__autoai-host__Emit → Emit；mcp__session__ViewSession → mcp__autoai-session__ViewSession。
func ToolNameAliases(name string) []string {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	var out []string
	const hostPref = "mcp__autoai-host__"
	if strings.HasPrefix(name, hostPref) {
		out = append(out, strings.TrimPrefix(name, hostPref))
	}
	const mcpPref = "mcp__"
	if strings.HasPrefix(name, mcpPref) {
		rest := strings.TrimPrefix(name, mcpPref)
		server, tool, ok := strings.Cut(rest, "__")
		if ok && server != "" && tool != "" {
			if strings.HasPrefix(server, "autoai-") {
				out = append(out, MCPToolName(strings.TrimPrefix(server, "autoai-"), tool))
			} else {
				out = append(out, MCPToolName("autoai-"+server, tool))
			}
		}
	} else {
		// 裸名 ↔ Cursor 下的 autoai-host 全名
		out = append(out, MCPToolName("autoai-host", name))
	}
	return out
}

func lookupTool(byName map[string]Tool, name string) Tool {
	if t := byName[name]; t != nil {
		return t
	}
	for _, alt := range ToolNameAliases(name) {
		if t := byName[alt]; t != nil {
			return t
		}
	}
	return nil
}

// NewMCPTool 把 MCP 远端工具包装成本包 Tool。
// bare=true 表示平台 autoai-host 工具：用远端原名且串行执行（操控页签/工作环境）；
// 否则加 mcp__<server>__ 前缀并允许同轮并行。
func NewMCPTool(remote mcp.Tool, bare bool) Tool {
	return mcpTool{remote: remote, bare: bare}
}
