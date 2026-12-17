package channel

import (
	"context"
	"fmt"
	"strings"

	"autoai/agent/internal/desktop"
)

// excludeGitScript 在会话目录所在 git 仓库的 info/exclude 追加 .cursor/（已有则不动；不在仓库内直接结束）。
const excludeGitScript = `cd "$1" 2>/dev/null || exit 0
[ "$(git rev-parse --is-inside-work-tree 2>/dev/null)" = "true" ] || exit 0
f="$(git rev-parse --git-path info/exclude)" || exit 1
mkdir -p "$(dirname "$f")" && touch "$f" || exit 1
grep -qxF '.cursor/' "$f" && exit 0
if [ -s "$f" ] && [ -n "$(tail -c1 "$f")" ]; then echo >> "$f"; fi
echo '.cursor/' >> "$f"`

// excludeCursorDirFromGit 在工作空间内把 .cursor/ 写入仓库 info/exclude，避免平台写入的 skills/mcp 弄脏 git status。
func excludeCursorDirFromGit(ctx context.Context, desk desktop.Executor, cwd string) error {
	res, err := desk.Exec(ctx, desktop.ExecReq{
		Argv:      []string{"bash", "-c", excludeGitScript, "exclude-cursor", cwd},
		Dir:       ".",
		TimeoutMs: 15000,
	})
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("git info/exclude: %s", strings.TrimSpace(res.Stderr))
	}
	return nil
}
