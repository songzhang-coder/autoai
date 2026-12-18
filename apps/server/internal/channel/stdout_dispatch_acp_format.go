package channel

import (
	"encoding/json"
	"strings"

	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/common/tooltitle"
)

func acpToolUseMessage(toolCallID, name string, input any, startedAt string) map[string]any {
	if input == nil {
		input = map[string]any{}
	}
	block := map[string]any{
		"type":  "tool_use",
		"id":    toolCallID,
		"name":  name,
		"input": input,
	}
	if title := tooltitle.FromInput(input); title != "" {
		block["title"] = title
	}
	if startedAt != "" {
		block["startedAt"] = startedAt
	}
	return map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"role":    "assistant",
			"content": []any{block},
		},
	}
}

func acpToolResultMessage(toolCallID, content string, isError bool, durationMs int) map[string]any {
	block := map[string]any{
		"type":        "tool_result",
		"tool_use_id": toolCallID,
		"content":     content,
		"durationMs":  durationMs,
	}
	if isError {
		block["is_error"] = true
	}
	return map[string]any{
		"type": "user",
		"message": map[string]any{
			"role":    "user",
			"content": []any{block},
		},
	}
}

// acpKindToToolName 将 ACP tool kind 映射为前端已注册的工具名。
// title 是人类可读摘要（Shell 时常为整段 command），不能当 name，否则顶栏会与入参摘要重复。
func acpKindToToolName(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "execute":
		return "Bash"
	case "read":
		return "Read"
	case "edit":
		return "Edit"
	case "write":
		// Cursor 写入常用 kind=write；与 edit 一样落到文件变更类。
		return "Write"
	case "delete":
		return "Delete"
	case "move":
		return "Move"
	case "search":
		return "Grep"
	case "fetch":
		return "Fetch"
	case "think":
		return "Think"
	default:
		return ""
	}
}

// acpUpdateToolName 读 ACP update.name（如 writeToolCall / read_file）并归一成前端工具短名。
func acpUpdateToolName(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "write", "writetoolcall", "write_file":
		return "Write"
	case "edit", "edittoolcall", "strreplace", "search_replace", "applypatch", "apply_patch":
		return "Edit"
	case "delete", "deletetoolcall", "delete_file":
		return "Delete"
	case "read", "readtoolcall", "read_file":
		return "Read"
	case "execute", "bash", "shell":
		return "Bash"
	default:
		return ""
	}
}

// acpPreferToolName 后续 update 常缺 kind/title，算出 "tool" 时保留已归一的短名（避免 Edit→tool）。
func acpPreferToolName(prev, next string) string {
	prev = strings.TrimSpace(prev)
	next = strings.TrimSpace(next)
	if next == "" {
		return prev
	}
	if strings.EqualFold(next, "tool") && prev != "" && !strings.EqualFold(prev, "tool") {
		return prev
	}
	return next
}

// acpToolDisplayName 解析工具展示名：优先 MCP rawInput；其次 ACP kind / update.name；最后才用短 title。
func acpToolDisplayName(update map[string]any) string {
	raw, _ := update["rawInput"].(map[string]any)
	if raw != nil {
		toolName := strings.TrimSpace(stringValue(raw["toolName"], ""))
		if toolName != "" {
			provider := strings.TrimSpace(stringValue(raw["providerIdentifier"], ""))
			if provider != "" {
				return "mcp__" + provider + "__" + toolName
			}
			// Cursor 本机工具：rawInput.toolName 也走归一（writeToolCall → Write）。
			if name := acpUpdateToolName(toolName); name != "" {
				return name
			}
			return toolName
		}
	}
	if name := acpKindToToolName(stringValue(update["kind"], "")); name != "" {
		return name
	}
	if name := acpUpdateToolName(stringValue(update["name"], "")); name != "" {
		return name
	}
	title := strings.TrimSpace(stringValue(update["title"], "tool"))
	// Cursor 常把「Write /abs/path」整段放进 title；先取首词归一，再决定是否当摘要丢掉。
	if fields := strings.Fields(title); len(fields) > 0 {
		if name := acpUpdateToolName(fields[0]); name != "" {
			return name
		}
	}
	// 含空白或过长的 title 多半是命令/摘要，不是工具短名。
	if title == "" || len(title) > 32 || strings.ContainsAny(title, " \t\n") {
		return "tool"
	}
	if name := acpUpdateToolName(title); name != "" {
		return name
	}
	return title
}

// acpToolInput 从 ACP tool_call 组装 tool_use.input（rawInput/input + locations/content.path）。
func acpToolInput(update map[string]any) any {
	input := map[string]any{}
	switch raw := update["rawInput"].(type) {
	case map[string]any:
		for key, value := range raw {
			input[key] = value
		}
	case nil:
		if other, ok := update["input"].(map[string]any); ok && other != nil {
			for key, value := range other {
				input[key] = value
			}
		} else if other, ok := update["input"]; ok && other != nil {
			return other
		}
	default:
		if raw != nil {
			return raw
		}
	}
	// Cursor MCP rawInput 常为 {args, providerIdentifier, toolName}；落库写成扁平 args，与 agentloop 一致。
	input = tools.FlattenMCPEnvelope(input)
	if _, hasPath := input["path"]; !hasPath {
		if _, hasFilePath := input["file_path"]; !hasFilePath {
			if path := strings.TrimSpace(stringValue(input["target_file"], "")); path != "" {
				// Cursor 部分写入工具用 target_file，归一成 path 供前端收集。
				input["path"] = path
			} else if path := acpLocationsPath(update["locations"]); path != "" {
				input["path"] = path
			} else if path := acpContentPath(update["content"]); path != "" {
				// Cursor Edit：常省略 rawInput/locations，只在 content.diff 带 path。
				input["path"] = path
			}
		}
	}
	// 把 content.diff 的 oldText/newText 写入 input，变更页才能还原增删正文。
	if diffPath, oldText, newText := acpContentDiffTexts(update["content"]); diffPath != "" || oldText != "" || newText != "" {
		if _, hasPath := input["path"]; !hasPath {
			if _, hasFilePath := input["file_path"]; !hasFilePath && diffPath != "" {
				input["path"] = diffPath
			}
		}
		if _, ok := input["oldText"]; !ok && oldText != "" {
			input["oldText"] = oldText
		}
		if _, ok := input["newText"]; !ok && newText != "" {
			input["newText"] = newText
		}
	}
	// execute：首包常只有 title（命令摘要），尚无 rawInput.command；先用 title 填上避免空标题。
	if strings.EqualFold(strings.TrimSpace(stringValue(update["kind"], "")), "execute") {
		if cmd := strings.TrimSpace(stringValue(input["command"], "")); cmd == "" {
			if title := strings.TrimSpace(stringValue(update["title"], "")); title != "" {
				input["command"] = title
			}
		}
	}
	return input
}

// acpLocationsPath 取 ACP locations 首个有效 path，补齐 Read/Edit 等缺 rawInput.path 的调用。
func acpLocationsPath(value any) string {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			loc, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if path := stringValue(loc["path"], ""); path != "" {
				return path
			}
		}
	case map[string]any:
		return stringValue(typed["path"], "")
	}
	return ""
}

// acpContentDiffTexts 从 ACP content.diff 取出 path / oldText / newText（多块时拼接）。
func acpContentDiffTexts(value any) (path, oldText, newText string) {
	switch typed := value.(type) {
	case []any:
		var oldParts, newParts []string
		for _, item := range typed {
			p, o, n := acpContentDiffTexts(item)
			if path == "" && p != "" {
				path = p
			}
			if o != "" {
				oldParts = append(oldParts, o)
			}
			if n != "" {
				newParts = append(newParts, n)
			}
		}
		return path, strings.Join(oldParts, "\n"), strings.Join(newParts, "\n")
	case map[string]any:
		switch stringValue(typed["type"], "") {
		case "diff":
			return stringValue(typed["path"], ""), stringValue(typed["oldText"], ""), stringValue(typed["newText"], "")
		case "content":
			return acpContentDiffTexts(typed["content"])
		}
	}
	return "", "", ""
}

// acpContentPath 从 ACP tool_call content（优先 diff.path）提取文件路径。
func acpContentPath(value any) string {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if path := acpContentBlockPath(item); path != "" {
				return path
			}
		}
	default:
		return acpContentBlockPath(value)
	}
	return ""
}

func acpContentBlockPath(value any) string {
	block, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	switch stringValue(block["type"], "") {
	case "diff":
		return stringValue(block["path"], "")
	case "content":
		// 嵌套 content 块本身无 path；若外层误带 path 仍可读。
		if path := stringValue(block["path"], ""); path != "" {
			return path
		}
		return acpContentBlockPath(block["content"])
	default:
		return stringValue(block["path"], "")
	}
}

// acpToolResultText 组装工具结果正文：先展平 content 块，再读 Cursor 的 rawOutput。
func acpToolResultText(update map[string]any) string {
	if text := contentBlocksText(update["content"]); text != "" {
		return text
	}
	return acpRawOutputText(update["rawOutput"])
}

// acpRawOutputText 将 Cursor ACP rawOutput（stdout/stderr/content/结构化对象）转为可读文本。
func acpRawOutputText(raw any) string {
	switch typed := raw.(type) {
	case nil:
		return ""
	case string:
		return typed
	case map[string]any:
		parts := make([]string, 0, 2)
		if stdout, ok := typed["stdout"].(string); ok && stdout != "" {
			parts = append(parts, stdout)
		}
		if stderr, ok := typed["stderr"].(string); ok && stderr != "" {
			parts = append(parts, stderr)
		}
		if len(parts) > 0 {
			return strings.Join(parts, "")
		}
		if content, ok := typed["content"]; ok && content != nil {
			switch c := content.(type) {
			case string:
				if c != "" {
					return c
				}
			default:
				if encoded, err := json.MarshalIndent(c, "", "  "); err == nil {
					return string(encoded)
				}
			}
		}
		if errMsg := stringValue(typed["error"], ""); errMsg != "" {
			return errMsg
		}
		encoded, err := json.MarshalIndent(typed, "", "  ")
		if err != nil {
			return ""
		}
		text := string(encoded)
		if text == "{}" || text == "null" {
			return ""
		}
		return text
	default:
		encoded, err := json.MarshalIndent(typed, "", "  ")
		if err != nil {
			return ""
		}
		return string(encoded)
	}
}

// acpDiffBlockText 将 ACP diff 块格式化为可展示文本。
func acpDiffBlockText(block map[string]any) string {
	path := stringValue(block["path"], "")
	oldText, _ := block["oldText"].(string)
	newText, _ := block["newText"].(string)
	var b strings.Builder
	if path != "" {
		b.WriteString("--- ")
		b.WriteString(path)
		b.WriteByte('\n')
		b.WriteString("+++ ")
		b.WriteString(path)
		b.WriteByte('\n')
	}
	if oldText != "" {
		b.WriteString(oldText)
		if !strings.HasSuffix(oldText, "\n") {
			b.WriteByte('\n')
		}
	}
	if newText != "" {
		b.WriteString(newText)
	}
	return b.String()
}
