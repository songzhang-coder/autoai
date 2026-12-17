package desktop

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"strings"
)

// CopyWorkspaceTree 把 src 工作区相对目录 relRoot 下的文件逐个写到 dst（可跨设备）。
// 源目录不存在视为 0 文件成功；单文件失败整次返回错误。
func CopyWorkspaceTree(ctx context.Context, src, dst Executor, relRoot string) (int, error) {
	if src == nil || dst == nil {
		return 0, errors.New("src and dst desks are required")
	}
	relRoot = path.Clean(strings.ReplaceAll(strings.TrimSpace(relRoot), `\`, "/"))
	if relRoot == "" || relRoot == "." || relRoot == "/" || strings.HasPrefix(relRoot, "../") || strings.Contains(relRoot, "/../") {
		return 0, errors.New("invalid workspace relative root")
	}
	ents, err := src.ReadDir(ctx, relRoot, true)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, nil
		}
		if _, stErr := src.Stat(ctx, relRoot); stErr != nil && errors.Is(stErr, fs.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	n := 0
	for _, e := range ents {
		if e.IsDir {
			continue
		}
		rel := path.Clean(strings.ReplaceAll(e.Name, `\`, "/"))
		if rel == "." || rel == "" || strings.HasPrefix(rel, "../") {
			continue
		}
		from := path.Join(relRoot, rel)
		data, _, readErr := src.Read(ctx, from)
		if readErr != nil {
			return n, readErr
		}
		to := path.Join(relRoot, rel)
		if writeErr := dst.Write(ctx, to, data); writeErr != nil {
			return n, writeErr
		}
		n++
	}
	return n, nil
}
