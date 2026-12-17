package tools

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
)

type bashTool struct{}

func (bashTool) Name() string { return "Bash" }
func (bashTool) Description() string {
	return "Run a shell command in the session working directory and return its combined output. " +
		"Use it for tests, builds, linters, git, package managers and one-off scripts, keeping one logical step per call so the output stays readable. " +
		"Commands run non-interactively: pass flags that avoid prompts and disable pagers."
}
func (bashTool) InputSchema() map[string]any {
	return objectSchema(map[string]any{
		"command": map[string]any{"type": "string", "description": "Shell command line to execute, e.g. `go test ./internal/agentloop/...`"},
		"timeout": map[string]any{"type": "number", "description": "Timeout in milliseconds (default 120000, maximum 600000)"},
	}, []string{"command"})
}
func (bashTool) ConcurrencySafe() bool { return false }
func (bashTool) ReadOnly() bool        { return false }

func (bashTool) ReadOnlyInput(input map[string]any) bool {
	return bashCommandReadOnly(stringInput(input, "command"))
}
func (bashTool) ConcurrencySafeInput(input map[string]any) bool {
	return bashCommandReadOnly(stringInput(input, "command"))
}

func bashCommandReadOnly(cmd string) bool {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return false
	}
	if strings.Contains(cmd, "cd ") || strings.HasPrefix(cmd, "cd\t") || cmd == "cd" || strings.Contains(cmd, "\n") {
		return false
	}
	parts := splitShellList(cmd)
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		fields := strings.Fields(p)
		if len(fields) == 0 {
			return false
		}
		bin := filepath.Base(fields[0])
		switch bin {
		case "ls", "cat", "head", "tail", "wc", "pwd", "echo", "printf", "true", "false",
			"which", "type", "file", "stat", "tree", "find", "rg", "grep", "egrep", "fgrep",
			"awk", "sed", "sort", "uniq", "cut", "tr", "diff", "less", "more", "nl", "basename",
			"dirname", "realpath", "readlink", "env", "printenv", "date", "uname", "whoami",
			"id", "hostname", "sleep", "test", "[", "[[":
			if bin == "sed" {
				joined := strings.Join(fields, " ")
				if strings.Contains(joined, " -i") || strings.Contains(joined, " --in-place") {
					return false
				}
			}
			continue
		case "git":
			if len(fields) < 2 {
				return false
			}
			switch fields[1] {
			case "status", "log", "diff", "show", "ls-files", "rev-parse", "describe", "branch", "remote", "cat-file", "blame", "shortlog":
				continue
			default:
				return false
			}
		default:
			return false
		}
	}
	return true
}

// commandUsesChannelCLI 判断命令是否调用通道命令行。工人会话的工具列表不含它，出现该可执行文件就拒绝。
func commandUsesChannelCLI(cmd string) bool {
	for _, part := range splitShellList(cmd) {
		for _, field := range strings.Fields(part) {
			name := filepath.Base(strings.Trim(field, `"'`))
			if name == "im-cli" {
				return true
			}
		}
	}
	return false
}

func splitShellList(cmd string) []string {
	cmd = strings.ReplaceAll(cmd, "&&", ";")
	cmd = strings.ReplaceAll(cmd, "||", ";")
	cmd = strings.ReplaceAll(cmd, "|", ";")
	return strings.Split(cmd, ";")
}

func (bashTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	cmdLine := stringInput(input, "command")
	if cmdLine == "" {
		return Result{Content: "command is required", IsError: true}
	}
	if tc != nil && tc.Worker && commandUsesChannelCLI(cmdLine) {
		return Result{Content: "im-cli is not in this session's tools", IsError: true}
	}
	timeoutMs := intInput(input, "timeout", defaultBashTimeoutMs)
	if timeoutMs <= 0 {
		timeoutMs = defaultBashTimeoutMs
	}
	if timeoutMs > maxBashTimeoutMs {
		timeoutMs = maxBashTimeoutMs
	}
	cwd, fail := requireCWD(tc)
	if fail.IsError {
		return fail
	}
	desk, fail := requireDesktop(tc)
	if fail.IsError {
		return fail
	}
	res, err := desk.Exec(ctx, desktop.ExecReq{
		Argv:      []string{"bash", "-lc", cmdLine},
		Dir:       cwd,
		Env:       sessionEnviron(tc.Env),
		TimeoutMs: timeoutMs,
	})
	out := strings.TrimRight(res.Stdout+"\n"+res.Stderr, "\n")
	if res.TimedOut {
		if out == "" {
			out = fmt.Sprintf("timed out after %dms (no output)", timeoutMs)
		} else {
			out = fmt.Sprintf("timed out after %dms\n%s", timeoutMs, out)
		}
		return Result{Content: truncateResult(out), IsError: true}
	}
	if err == nil && res.ExitCode == 0 {
		if out == "" {
			out = "(no output)"
		}
		return Result{Content: truncateResult(out)}
	}
	if out == "" {
		if err != nil {
			out = err.Error()
		} else if res.ExitCode == 1 {
			out = "exit status 1 (no output); filter commands such as grep and find report 1 when nothing matches"
		} else if res.ExitCode < 0 {
			out = fmt.Sprintf("terminated by signal (exit %d)", res.ExitCode)
		} else {
			out = fmt.Sprintf("exit status %d (no output)", res.ExitCode)
		}
	}
	return Result{Content: truncateResult(out), IsError: true}
}

// sessionEnviron 会话 env 转成 KEY=VALUE 列表，作为工作空间内命令的附加环境；
// 身份（HOME/USER）与 PATH 由执行目标运行时按目标用户提供，网关进程自身环境不进入工作空间。
func sessionEnviron(env map[string]string) []string {
	out := make([]string, 0, len(env))
	for k, v := range env {
		if strings.TrimSpace(k) == "" || kernel.ModelRecordKey(k) {
			continue
		}
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}
