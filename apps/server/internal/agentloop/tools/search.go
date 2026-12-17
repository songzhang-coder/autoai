package tools

import (
	"context"
	"strings"

	"autoai/agent/internal/desktop"
)

type globTool struct{}

func (globTool) Name() string { return "Glob" }
func (globTool) Description() string {
	return "Find files by glob pattern, e.g. `**/*.go` or `apps/web/src/**/*.ts`, relative to the session working directory or an explicit path. " +
		"Results are sorted newest first and capped at 200 paths."
}
func (globTool) InputSchema() map[string]any {
	return objectSchema(map[string]any{
		"pattern": map[string]any{"type": "string", "description": "Glob pattern, e.g. `**/*.go`; a bare name such as `*.go` matches at any depth"},
		"path":    map[string]any{"type": "string", "description": "Directory to search from (default: session working directory)"},
	}, []string{"pattern"})
}
func (globTool) ConcurrencySafe() bool { return true }
func (globTool) ReadOnly() bool        { return true }

func (globTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	pattern := stringInput(input, "pattern")
	if pattern == "" {
		return Result{Content: "pattern is required", IsError: true}
	}
	root, fail := resolveSearchRoot(ctx, tc, stringInput(input, "path"))
	if fail.IsError {
		return fail
	}
	paths, err := tc.Desktop.Glob(ctx, desktop.GlobReq{Root: root, Pattern: pattern})
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	if len(paths) == 0 {
		return Result{Content: "No files found"}
	}
	return Result{Content: truncateResult(strings.Join(paths, "\n"))}
}

type grepTool struct{}

func (grepTool) Name() string { return "Grep" }
func (grepTool) Description() string {
	return "Search file contents with a regular expression (ripgrep syntax) and return matches with file paths and line numbers. " +
		"output_mode picks files_with_matches (default), content or count; glob narrows the file set, and bin directories, node_modules and vendor are skipped."
}
func (grepTool) InputSchema() map[string]any {
	return objectSchema(map[string]any{
		"pattern": map[string]any{"type": "string", "description": "Regular expression to search for, e.g. `func \\w+Handler`"},
		"path":    map[string]any{"type": "string", "description": "File or directory to search (default: session working directory)"},
		"glob":    map[string]any{"type": "string", "description": "Only search files matching this glob, e.g. `*.go` or `src/**/*.ts`"},
		"output_mode": map[string]any{
			"type":        "string",
			"enum":        []any{"content", "files_with_matches", "count"},
			"description": "content shows matching lines with context, files_with_matches lists paths (default), count reports matches per file",
		},
		"head_limit": map[string]any{"type": "number", "description": "Maximum number of results to return (default 250)"},
		"-i":         map[string]any{"type": "boolean", "description": "Case-insensitive search (default false)"},
	}, []string{"pattern"})
}
func (grepTool) ConcurrencySafe() bool { return true }
func (grepTool) ReadOnly() bool        { return true }

func (grepTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	pattern := stringInput(input, "pattern")
	if pattern == "" {
		return Result{Content: "pattern is required", IsError: true}
	}
	root, fail := resolveSearchRoot(ctx, tc, stringInput(input, "path"))
	if fail.IsError {
		return fail
	}
	mode := strings.TrimSpace(stringInput(input, "output_mode"))
	if mode == "" {
		mode = "files_with_matches"
	}
	head := intInput(input, "head_limit", defaultGrepHeadLimit)
	if _, ok := input["head_limit"]; ok && head == 0 {
		head = 0
	} else if head <= 0 {
		head = defaultGrepHeadLimit
	}
	lines, err := tc.Desktop.Grep(ctx, desktop.GrepReq{
		Root:        root,
		Pattern:     pattern,
		Glob:        stringInput(input, "glob"),
		Mode:        mode,
		Insensitive: boolInput(input, "-i"),
		Limit:       head,
	})
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	if len(lines) == 0 {
		return Result{Content: "No matches found"}
	}
	return Result{Content: truncateResult(strings.Join(lines, "\n"))}
}
