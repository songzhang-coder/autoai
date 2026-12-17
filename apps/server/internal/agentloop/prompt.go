package agentloop

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
)

// SystemSection 系统提示的一段（UI 查看 Context 用）。
type SystemSection struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

// promptBlocks 生成 Environment / Skills 原文（不含 PROMPT_* 追加）。
// 工具说明只走请求里的 tools schema，系统提示不再重复短索引。
// terminals 为本用户工作环境列表；可空。
func promptBlocks(cwd string, facts workspaceFacts, env map[string]string, skills []kernel.RuntimeSkill, terminals []tools.TerminalInfo) (environmentBlock, skillsBlock string) {
	var envParts []string
	if cwd != "" {
		var b strings.Builder
		b.WriteString("# Environment\n")
		fmt.Fprintf(&b, "Working directory: %s\n", cwd)
		b.WriteString("This path is inside the session-bound workspace. Tool paths resolve relative to it; git clone and file edits land here.\n")
		fmt.Fprintf(&b, "Today: %s\n", time.Now().Format("2006-01-02"))
		b.WriteString(facts.gitLine)
		for _, f := range facts.docs {
			fmt.Fprintf(&b, "\n# %s\n%s\n", filepath.Base(f.Path), f.Content)
		}
		envParts = append(envParts, strings.TrimRight(b.String(), "\n"))
	}
	if block := strings.TrimSpace(tools.FormatEnvironmentsPrompt(env, terminals)); block != "" {
		envParts = append(envParts, block)
	}
	if len(envParts) > 0 {
		environmentBlock = strings.Join(envParts, "\n\n") + "\n"
	}

	if len(skills) > 0 {
		var b strings.Builder
		b.WriteString("Available skills (use the Skill tool to load full instructions):\n")
		for _, s := range skills {
			if s.Description != "" {
				fmt.Fprintf(&b, "- %s: %s\n", s.Name, truncateRunes(s.Description, 160))
			} else {
				fmt.Fprintf(&b, "- %s\n", s.Name)
			}
		}
		b.WriteString("Loading a skill returns its entry document plus the whole skill directory: the file list, with small text files inlined. " +
			"Skill files ship with the plugin, outside this working directory — reach them as \"$AUTOAI_SKILL_DIR_<SKILL>/<relative path>\" " +
			"(name upper-cased, non-alphanumeric becomes _), or via AUTOAI_PLUGIN_ROOT_<PLUGIN> / AUTOAI_PLUGIN_ROOTS, " +
			"instead of a path relative to the working directory.\n")
		skillsBlock = b.String()
	}
	return environmentBlock, skillsBlock
}

// buildSystemPrompt 内置基线 + Session rules + 工作区环境 + 助手记忆 + 技能索引；
// 用户级 PROMPT_* 键按 kernel.ApplyPromptSections 的 A 规则覆盖或追加。
func buildSystemPrompt(specPrompt, cwd string, facts workspaceFacts, memory MemoryDoc, toolList []tools.Tool, env map[string]string, skills []kernel.RuntimeSkill, terminals []tools.TerminalInfo) string {
	_ = toolList
	environmentBlock, skillsBlock := promptBlocks(cwd, facts, env, skills, terminals)
	return kernel.ApplyPromptSections(defaultSystemPrompt, specPrompt, environmentBlock, memoryBlock(memory), skillsBlock, "", env)
}

// InspectSystemSectionsFromSpec 按 RuntimeSpec 拆出 System 各段（不含工作区 AGENTS.md / git 行探测）。
func InspectSystemSectionsFromSpec(spec kernel.RuntimeSpec, cwd string, memory MemoryDoc) []SystemSection {
	if memory.Path == "" {
		memory = memoryFromEnv(spec.Env)
	}
	return inspectSystemSections(spec.SessionContext(), cwd, workspaceFacts{}, memory, spec.Env, spec.Skills, nil)
}

// InspectSystemSectionsFromEnv 在 RuntimeSpec 不可用时，仅凭会话 env 拆出 Baseline / Session rules / Environment 骨架。
func InspectSystemSectionsFromEnv(env map[string]string, cwd string) []SystemSection {
	return inspectSystemSections("", cwd, workspaceFacts{}, memoryFromEnv(env), env, nil, nil)
}

// inspectSystemSections 按实际组装口径拆出 System 各段，供 UI 查看固定 Context。
func inspectSystemSections(specPrompt, cwd string, facts workspaceFacts, memory MemoryDoc, env map[string]string, skills []kernel.RuntimeSkill, terminals []tools.TerminalInfo) []SystemSection {
	environmentBlock, skillsBlock := promptBlocks(cwd, facts, env, skills, terminals)

	baseline := kernel.PromptSection(env, kernel.KeyPromptBaseline)
	if baseline == "" {
		baseline = defaultSystemPrompt
	}

	var rulesBody strings.Builder
	if rules := kernel.PromptSection(env, kernel.KeyPromptSessionRules); rules != "" {
		rulesBody.WriteString(rules)
	}
	if sc := strings.TrimSpace(specPrompt); sc != "" {
		if rulesBody.Len() > 0 {
			rulesBody.WriteString("\n\n")
		}
		rulesBody.WriteString(sc)
	}

	environmentBody := strings.TrimRight(environmentBlock, "\n")
	if note := kernel.PromptSection(env, kernel.KeyPromptEnvironment); note != "" {
		if environmentBody != "" {
			environmentBody += "\n"
		}
		environmentBody += note
	}

	skillsBody := strings.TrimRight(skillsBlock, "\n")
	if note := kernel.PromptSection(env, kernel.KeyPromptSkillsNote); note != "" {
		if skillsBody != "" {
			skillsBody += "\n"
		}
		skillsBody += note
	}

	toolsBody := kernel.PromptSection(env, kernel.KeyPromptToolsNote)

	out := []SystemSection{{ID: "baseline", Title: "Baseline", Body: baseline}}
	if rulesBody.Len() > 0 {
		out = append(out, SystemSection{ID: "session_rules", Title: "Session rules", Body: rulesBody.String()})
	}
	if environmentBody != "" {
		out = append(out, SystemSection{ID: "environment", Title: "Environment", Body: environmentBody})
	}
	if memBody := strings.TrimRight(memoryBlock(memory), "\n"); memBody != "" {
		out = append(out, SystemSection{ID: "memory", Title: "Memory", Body: memBody})
	}
	if skillsBody != "" {
		out = append(out, SystemSection{ID: "skills", Title: "Skills", Body: skillsBody})
	}
	if toolsBody != "" {
		out = append(out, SystemSection{ID: "tools", Title: "Tools", Body: toolsBody})
	}
	return out
}

// rememberWorkspaceDocs 把已注入系统提示词的工作区文档记为已读，模型可直接 Edit。
func rememberWorkspaceDocs(files *tools.ReadFileCache, facts workspaceFacts) {
	for _, f := range facts.docs {
		files.RememberRead(f.Path, f.Mtime, 1, 2000, f.Content, f.Partial)
	}
}

// workspaceDocFiles 经工作空间读取会话工作目录下的 AGENTS.md；路径口径与 Read 工具一致（cwd 拼文件名），超长截断。
func workspaceDocFiles(ctx context.Context, desk desktop.Executor, cwd string) []tools.ReadFileEntry {
	var out []tools.ReadFileEntry
	for _, name := range []string{"AGENTS.md"} {
		path := filepath.Join(cwd, name)
		raw, info, err := desk.Read(ctx, path)
		if err != nil || info.IsDir || len(raw) == 0 {
			continue
		}
		text := strings.TrimSpace(string(raw))
		partial := false
		if utf8.RuneCountInString(text) > 32000 {
			text = string([]rune(text)[:32000]) + "\n…"
			partial = true
		}
		out = append(out, tools.ReadFileEntry{
			Path: path, Mtime: info.ModTime, Offset: 1, Limit: 2000,
			FromRead: true, Partial: partial, Content: text,
		})
	}
	return out
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

