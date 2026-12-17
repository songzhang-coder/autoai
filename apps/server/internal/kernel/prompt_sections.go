package kernel

import "strings"

// 提示词分段键。会话级写入进入 SessionEnv；用户级由 prompt 插件编辑作底。空 = 平台默认；非空按段替换或追加。
const (
	KeyPromptBaseline     = "PROMPT_BASELINE"
	KeyPromptSessionRules = "PROMPT_SESSION_RULES"
	KeyPromptEnvironment  = "PROMPT_ENVIRONMENT"
	KeyPromptSkillsNote   = "PROMPT_SKILLS_NOTE"
	KeyPromptToolsNote    = "PROMPT_TOOLS_NOTE"
)

// PromptSectionKeys 全部提示词分段键，顺序与编辑页签一致。
var PromptSectionKeys = []string{
	KeyPromptBaseline,
	KeyPromptSessionRules,
	KeyPromptEnvironment,
	KeyPromptSkillsNote,
	KeyPromptToolsNote,
}

// IsPromptSectionKey 键是否为提示词分段（进 SessionEnv 供页签编辑，不进 SessionContext 的 KEY=value 行）。
func IsPromptSectionKey(key string) bool {
	switch key {
	case KeyPromptBaseline, KeyPromptSessionRules, KeyPromptEnvironment, KeyPromptSkillsNote, KeyPromptToolsNote:
		return true
	default:
		return false
	}
}

// PromptSection 取 env 中分段正文；缺省或空白视为未配置。
func PromptSection(env map[string]string, key string) string {
	if env == nil {
		return ""
	}
	return strings.TrimSpace(env[key])
}

// ApplyPromptSections 按 A 规则拼 agentloop 系统提示：
// 稳定前缀在前（baseline + skills），易变后缀在后（session rules / environment / memory），
// 便于 openai 兼容网关按前缀自动缓存；tools 块仅保留 PROMPT_TOOLS_NOTE（工具 schema 走请求体）。
func ApplyPromptSections(defaultBaseline, sessionContext, environmentBlock, memoryBlock, skillsBlock, toolsBlock string, env map[string]string) string {
	baseline := PromptSection(env, KeyPromptBaseline)
	if baseline == "" {
		baseline = defaultBaseline
	}
	var b strings.Builder
	b.WriteString(baseline)

	if skillsBlock != "" {
		b.WriteString("\n\n")
		b.WriteString(strings.TrimRight(skillsBlock, "\n"))
		b.WriteString("\n")
		if note := PromptSection(env, KeyPromptSkillsNote); note != "" {
			b.WriteString(note)
			b.WriteString("\n")
		}
	}

	rules := PromptSection(env, KeyPromptSessionRules)
	sessionContext = strings.TrimSpace(sessionContext)
	if rules != "" || sessionContext != "" {
		b.WriteString("\n\n# Session rules\n")
		if rules != "" {
			b.WriteString(rules)
			if sessionContext != "" {
				b.WriteString("\n\n")
				b.WriteString(sessionContext)
			}
		} else {
			b.WriteString(sessionContext)
		}
	}

	if environmentBlock != "" {
		b.WriteString("\n\n")
		b.WriteString(strings.TrimRight(environmentBlock, "\n"))
		if note := PromptSection(env, KeyPromptEnvironment); note != "" {
			b.WriteString("\n")
			b.WriteString(note)
		}
		b.WriteString("\n")
	}

	if memoryBlock != "" {
		b.WriteString("\n")
		b.WriteString(strings.TrimRight(memoryBlock, "\n"))
		b.WriteString("\n")
	}

	toolsNote := PromptSection(env, KeyPromptToolsNote)
	if toolsBlock != "" || toolsNote != "" {
		b.WriteString("\n")
		if toolsBlock != "" {
			b.WriteString(strings.TrimRight(toolsBlock, "\n"))
			b.WriteString("\n")
		}
		if toolsNote != "" {
			b.WriteString(toolsNote)
			b.WriteString("\n")
		}
	}

	return b.String()
}

// MemorySection 记忆注入：Notes（MEMORY.md）。
func MemorySection(path, content string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("# Memory\n")
	b.WriteString("## Notes\n")
	b.WriteString("Path: ")
	b.WriteString(path)
	b.WriteByte('\n')
	b.WriteString("Write user corrections, working preferences, and decisions that are not in the code or git into this file with Edit.\n")
	b.WriteString("Read the Index each turn. On a work turn, append a short note for a new correction.\n")
	if body := strings.TrimSpace(content); body != "" {
		b.WriteByte('\n')
		b.WriteString(body)
		b.WriteByte('\n')
	}
	return b.String()
}

// CursorPromptPrefix 拼 cursor-acp 每轮 prompt 前缀：基线、岗位职责、附加说明、SessionContext、Memory。
func CursorPromptPrefix(sessionContext string, env map[string]string, memoryBody string) string {
	var parts []string
	if baseline := PromptSection(env, KeyPromptBaseline); baseline != "" {
		parts = append(parts, baseline)
	}
	if rules := PromptSection(env, KeyPromptSessionRules); rules != "" {
		parts = append(parts, rules)
	}
	if note := PromptSection(env, KeyPromptEnvironment); note != "" {
		parts = append(parts, note)
	}
	if note := PromptSection(env, KeyPromptSkillsNote); note != "" {
		parts = append(parts, note)
	}
	if note := PromptSection(env, KeyPromptToolsNote); note != "" {
		parts = append(parts, note)
	}
	if sc := strings.TrimSpace(sessionContext); sc != "" {
		parts = append(parts, sc)
	}
	if mem := MemorySection(strings.TrimSpace(env[KeyMemory]), memoryBody); mem != "" {
		parts = append(parts, strings.TrimRight(mem, "\n"))
	}
	return strings.Join(parts, "\n\n")
}
