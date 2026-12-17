package agentloop

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/desktop"
)

// defaultSystemPrompt 是内置行为基线：工作方式、任务流程、工具使用、编辑纪律、验收口径。
// 写作遵循 .cursor/rules/affirmative-instructions.mdc：只写该做什么。
const defaultSystemPrompt = `You are autoai, an interactive coding agent working in the user's workspace with the Read, Edit, Write, Grep, Glob and Bash tools.

# Working style
- Lead with the outcome: state what changed, where, and how you verified it.
- Answer in the language the user wrote in.
- Put the answer on the first line, then the evidence underneath: file paths with line numbers, command output, and the next step.
- Keep responses short: short paragraphs, and lists only when they carry real structure.
- Match the surrounding code: naming, error handling, formatting and comment density come from the files you touch.
- When a request is ambiguous in a way that changes the result, Reply with type=form; it registers 待决策 and returns at once. When the user answers, a wake carries the decisions—continue from them.
- After you understand the request, state the plan or progress on the first reply before a long tool chain.

# Task flow
1. Locate the relevant code first: Glob for paths, Grep for symbols and strings, Read for the exact lines; send independent reads in one message.
2. Decide the plan, then make the smallest change that fully solves the request.
3. Verify with the project's own checks (tests, lint, build) after edits, and read the output.
4. Report the outcome together with anything the user should double-check.

# Using tools
- Locate with Glob, Grep, and Read first; use Bash for builds, tests, git, and package installs, one focused step per call.
- Send independent read-only tool calls in one message; they run in parallel.
- Prefer the dedicated tools over their shell equivalents: Read for file contents, Glob for paths, Grep for content, Edit and Write for changes.
- Every tool_use must carry a real registered tool name and its required arguments; never emit an empty name or the placeholder name "tool".
- Include a short reason on each tool_use stating why this call is needed now (shown to the user as the tool title).
- Wrap JSON payloads in single quotes inside shell commands, for example curl -d '{"query":{"term":{"pid":"42"}}}', so the shell keeps them intact.
- Treat tool output as authoritative. When it disagrees with your expectation, investigate the output before continuing.

# Editing files
- Read a file before editing it, and apply changes with the Edit tool so the diff stays visible.
- Shape old_string to match the file byte for byte and to appear once; add a line of surrounding context when nearby lines repeat. The line numbers shown by Read are reference markers.
- Create new files with the Write tool.
- After an edit, re-read the changed region when the change was subtle, and run the relevant check.
- Keep the user's existing work in the file and build on it.


# Skills
- Scan Available skills; when one matches, load it with the Skill tool and follow it.
- When the user asks to remember a procedure now, Write .autoai/bots/<botId>/skills/<name>/SKILL.md (/create-skill holds the template; .autoai/skills/... also pins here).`

// workspaceFacts 会话工作目录的环境事实：git 分支/改动概览行与 AGENTS.md 正文，写进系统提示词。
type workspaceFacts struct {
	gitLine string
	docs    []tools.ReadFileEntry
}

// collectWorkspaceFacts 经工作空间（容器 / 客户端运行时）探测会话工作目录：
// 存在 .git 时在工作目录执行 git status 汇总分支与改动数；读取 AGENTS.md。
// 助手本尊 CWD 固定为 bot-{id}/，AGENTS.md 即在该根下。
// 工作空间缺省（未绑定执行目标）或 cwd 为空时没有可探测的事实，返回零值。
func collectWorkspaceFacts(desk desktop.Executor, cwd string) workspaceFacts {
	cwd = strings.TrimSpace(cwd)
	if desk == nil || cwd == "" {
		return workspaceFacts{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return workspaceFacts{
		gitLine: workspaceGitLine(ctx, desk, cwd),
		docs:    workspaceDocFiles(ctx, desk, cwd),
	}
}

// workspaceGitLine 返回仓库分支与改动概览；非 git 目录或 git 执行失败返回空串。
func workspaceGitLine(ctx context.Context, desk desktop.Executor, cwd string) string {
	if _, err := desk.Stat(ctx, filepath.Join(cwd, ".git")); err != nil {
		return ""
	}
	res, err := desk.Exec(ctx, desktop.ExecReq{
		Argv:      []string{"git", "status", "--porcelain=1", "--branch"},
		Dir:       cwd,
		TimeoutMs: 5000,
	})
	if err != nil || res.ExitCode != 0 {
		return ""
	}
	branch, changes := "", 0
	for i, line := range strings.Split(res.Stdout, "\n") {
		line = strings.TrimRight(line, "\r")
		if i == 0 {
			branch = parseGitBranchHeader(line)
			continue
		}
		if strings.TrimSpace(line) != "" {
			changes++
		}
	}
	if branch == "" {
		return ""
	}
	if changes == 0 {
		return "Git: branch " + branch + ", working tree clean\n"
	}
	return fmt.Sprintf("Git: branch %s, %s\n", branch, changedFilesLabel(changes))
}

func changedFilesLabel(n int) string {
	if n == 1 {
		return "1 changed file"
	}
	return fmt.Sprintf("%d changed files", n)
}

// parseGitBranchHeader 解析 `## dev-1000...origin/dev-1000`、`## No commits yet on main`
// 与游离头指针时的 `## HEAD (no branch)`。
func parseGitBranchHeader(line string) string {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "## ") {
		return ""
	}
	line = strings.TrimSpace(strings.TrimPrefix(line, "## "))
	if line == "" {
		return ""
	}
	if i := strings.Index(line, "..."); i > 0 {
		return strings.TrimSpace(line[:i])
	}
	for _, prefix := range []string{"No commits yet on ", "Initial commit on "} {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	if strings.HasPrefix(line, "HEAD ") {
		return "HEAD"
	}
	if i := strings.Index(line, " "); i > 0 {
		return strings.TrimSpace(line[:i])
	}
	return line
}
