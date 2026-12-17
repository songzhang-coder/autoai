package tools

import (
	"strings"
)

// DefaultTools 返回 P0+P1 内置工具（不含 MCP）。
func DefaultTools() []Tool {
	return []Tool{
		bashTool{},
		readTool{},
		writeTool{},
		editTool{},
		globTool{},
		grepTool{},
		skillTool{},
		webFetchTool{},
		notebookTool{},
	}
}

// BotTools 助手本尊调度机内置工具：记忆轻读写与 Skill；无 Bash / WebFetch / Notebook。
func BotTools() []Tool {
	return []Tool{
		readTool{},
		writeTool{},
		editTool{},
		globTool{},
		grepTool{},
		skillTool{},
		liveTool{},
	}
}

// HostTools 返回 autoai-host MCP 的常驻工具：Emit、Reply。
// OpenUrl / Browser* / Computer* 同属 computer MCP。
func HostTools() []Tool {
	return []Tool{emitTool{}, replyTool{}}
}

// RemoteTools 返回 computer MCP 的远控工具：ListTerminals、OpenUrl、Browser*、Computer*。
func RemoteTools() []Tool {
	base := []Tool{listTerminalsTool{}, openUrlTool{}, browserObserveTool{}, browserActTool{}, browserCloseTool{}}
	return append(base, ComputerTools()...)
}

// FilterRemoteByCaps 按能力并集裁剪 computer MCP 工具目录。
// ListTerminals 始终保留；无 rc2 去掉 Computer*；无 cdp 去掉 OpenUrl / Browser*。
func FilterRemoteByCaps(list []Tool, caps []string) []Tool {
	have := map[string]bool{}
	for _, c := range caps {
		have[strings.ToLower(strings.TrimSpace(c))] = true
	}
	out := make([]Tool, 0, len(list))
	for _, t := range list {
		name := t.Name()
		switch {
		case name == "ListTerminals":
			out = append(out, t)
			continue
		case strings.HasPrefix(name, "Computer"):
			if !have["rc2"] {
				continue
			}
		case name == "OpenUrl" || strings.HasPrefix(name, "Browser"):
			if !have["cdp"] {
				continue
			}
		}
		out = append(out, t)
	}
	return out
}

// Find 按名查找；兼容 Cursor / 旧前缀别名（Emit ↔ mcp__autoai-host__Emit，mcp__session__* ↔ mcp__autoai-session__*）。
func Find(tools []Tool, name string) Tool {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	byName := map[string]Tool{}
	for _, t := range tools {
		byName[t.Name()] = t
	}
	return lookupTool(byName, name)
}
