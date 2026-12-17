package tooltitle

import "strings"

// 列表标题字段：reason 优先，否则常见入参一行。
var listTitleKeys = []string{
	"reason",
	"command", "pattern", "file_path", "path",
	"title", "action", "prompt", "description", "query", "url", "skill",
}

const listTitleMaxRunes = 160

// FlattenMCPEnvelope 与 tools.FlattenMCPEnvelope 同口径（本包无依赖 agentloop）。
func FlattenMCPEnvelope(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	nested, ok := input["args"].(map[string]any)
	if !ok || len(nested) == 0 {
		return input
	}
	for k := range input {
		switch k {
		case "args", "providerIdentifier", "toolName":
			continue
		default:
			return input
		}
	}
	return nested
}

// FromInput 工具列表折叠标题：reason || 入参一行。
func FromInput(raw any) string {
	input, ok := raw.(map[string]any)
	if !ok || input == nil {
		return ""
	}
	input = FlattenMCPEnvelope(input)
	for _, key := range listTitleKeys {
		s, ok := input[key].(string)
		if !ok {
			continue
		}
		trimmed := strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
		if trimmed == "" {
			continue
		}
		runes := []rune(trimmed)
		if len(runes) > listTitleMaxRunes {
			return string(runes[:listTitleMaxRunes]) + "…"
		}
		return trimmed
	}
	return ""
}
