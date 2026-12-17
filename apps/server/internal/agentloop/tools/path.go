package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"autoai/agent/internal/kernel"
)

const cwdMissingMsg = "session working directory is missing"

// workspaceSkillsRoot 助手技能逻辑别名（相对工作区根写法）；有 botId 时落盘到 BotSkillsRel。
const workspaceSkillsRoot = ".autoai/skills"

const botSkillsMark = ".autoai/bots/"

// sessionCWD 返回会话工作目录绝对路径。
// 真相源唯一：Context.CWD，由 session 用 sessionenv.ResolveCWD 解析后注入。
func sessionCWD(tc *Context) string {
	if tc == nil {
		return ""
	}
	return strings.TrimSpace(tc.CWD)
}

func requireCWD(tc *Context) (root string, fail Result) {
	if root := sessionCWD(tc); root != "" {
		return root, Result{}
	}
	return "", Result{Content: cwdMissingMsg, IsError: true}
}

func botIDFromContext(tc *Context) string {
	if tc == nil || tc.Env == nil {
		return ""
	}
	return kernel.BotIDFromMemoryPath(tc.Env[kernel.KeyMemory])
}

// skillTailUnderRoot 若 p（正斜杠）落在 root 或其子路径下，返回相对 root 的尾段（可为空）与 ok。
func skillTailUnderRoot(p, root string) (tail string, ok bool) {
	p = strings.TrimPrefix(p, "./")
	if p == root {
		return "", true
	}
	if strings.HasPrefix(p, root+"/") {
		return strings.TrimPrefix(p, root+"/"), true
	}
	marker := "/" + root + "/"
	if i := strings.Index(p, marker); i >= 0 {
		return strings.TrimPrefix(p[i+len(marker):], "/"), true
	}
	if strings.HasSuffix(p, "/"+root) {
		return "", true
	}
	return "", false
}

// workspaceBotTreeRel 若 raw 指向助手隔离树（.autoai/bots/...），返回相对工作区根路径，避免拼进 bot CWD。
func workspaceBotTreeRel(raw string) (string, bool) {
	p := filepath.ToSlash(filepath.Clean(strings.TrimSpace(raw)))
	p = strings.TrimPrefix(p, "./")
	const mark = ".autoai/bots/"
	if i := strings.Index(p, mark); i >= 0 {
		return p[i:], true
	}
	if p == ".autoai/bots" {
		return p, true
	}
	return "", false
}

// workspaceSkillsRel 若 raw 指向技能树（逻辑别名或某助手 skills），返回相对工作区根的规范相对路径。
// botID 非空时一律钉到该助手 .autoai/bots/{botID}/skills/...。
func workspaceSkillsRel(raw, botID string) (string, bool) {
	p := filepath.ToSlash(filepath.Clean(strings.TrimSpace(raw)))
	p = strings.TrimPrefix(p, "./")

	var tail string
	var hit bool
	if t, ok := skillTailUnderRoot(p, workspaceSkillsRoot); ok {
		tail, hit = t, true
	}
	if !hit {
		// .autoai/bots/<any>/skills[/...]
		if i := strings.Index(p, botSkillsMark); i >= 0 {
			rest := p[i+len(botSkillsMark):]
			slash := strings.Index(rest, "/")
			if slash > 0 {
				rest = rest[slash+1:]
				if rest == "skills" || strings.HasPrefix(rest, "skills/") {
					tail = strings.TrimPrefix(strings.TrimPrefix(rest, "skills"), "/")
					hit = true
				}
			}
		}
	}
	if !hit {
		return "", false
	}
	if botID = strings.TrimSpace(botID); botID != "" {
		root := kernel.BotSkillsRel(botID)
		if root == "" {
			return "", false
		}
		if tail == "" {
			return root, true
		}
		return root + "/" + tail, true
	}
	if tail == "" {
		return workspaceSkillsRoot, true
	}
	return workspaceSkillsRoot + "/" + tail, true
}

// resolvePath 解析 Write/Edit 的目标路径：相对路径拼到会话 cwd 下，绝对路径原样使用；
// 技能路径（.autoai/skills 或 .autoai/bots/*/skills）有 botId 时钉到该助手 skills；
// `.autoai/bots/...`（含 MEMORY）一律钉在工作区根，不拼进 bot CWD。
func resolvePath(cwd, raw, botID string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", os.ErrInvalid
	}
	if rel, ok := workspaceSkillsRel(p, botID); ok {
		return rel, nil
	}
	if rel, ok := workspaceBotTreeRel(p); ok {
		return rel, nil
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p), nil
	}
	return filepath.Clean(filepath.Join(cwd, p)), nil
}

// resolveReadPath 相对路径相对会话 cwd，绝对路径按原样使用；技能与助手树按工作区根钉扎。
func resolveReadPath(tc *Context, raw string) (string, Result) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", Result{Content: "file_path is required", IsError: true}
	}
	if rel, ok := workspaceSkillsRel(p, botIDFromContext(tc)); ok {
		return rel, Result{}
	}
	if rel, ok := workspaceBotTreeRel(p); ok {
		return rel, Result{}
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p), Result{}
	}
	cwd, fail := requireCWD(tc)
	if fail.IsError {
		return "", fail
	}
	return filepath.Clean(filepath.Join(cwd, p)), Result{}
}

// resolveSearchRoot 解析 Glob/Grep 的搜索根目录（工作空间内路径），并经工作空间确认它是目录。
func resolveSearchRoot(ctx context.Context, tc *Context, raw string) (string, Result) {
	if tc == nil || tc.Desktop == nil {
		return "", Result{Content: "workspace is required", IsError: true}
	}
	raw = strings.TrimSpace(raw)
	var abs string
	if raw == "" {
		root, fail := requireCWD(tc)
		if fail.IsError {
			return "", fail
		}
		abs = root
	} else if rel, ok := workspaceSkillsRel(raw, botIDFromContext(tc)); ok {
		abs = rel
	} else if rel, ok := workspaceBotTreeRel(raw); ok {
		abs = rel
	} else {
		abs = filepath.Clean(raw)
		if !filepath.IsAbs(abs) {
			cwd, fail := requireCWD(tc)
			if fail.IsError {
				return "", fail
			}
			abs = filepath.Join(cwd, abs)
		}
	}
	info, err := tc.Desktop.Stat(ctx, abs)
	if err != nil {
		return "", Result{Content: pathLookupHint(tc, err), IsError: true}
	}
	if !info.IsDir {
		return "", Result{Content: abs + " is not a directory", IsError: true}
	}
	return abs, Result{}
}

// pathLookupHint 拼装路径不存在时的可执行提示：给出会话工作目录，并指向 Glob。
func pathLookupHint(tc *Context, err error) string {
	msg := err.Error()
	if cwd := sessionCWD(tc); cwd != "" {
		msg += "\nWorking directory: " + cwd + ". Use the Glob tool to locate the path."
	}
	return msg
}
