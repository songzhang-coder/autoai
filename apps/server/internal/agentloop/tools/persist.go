package tools

import (
	"autoai/agent/internal/desktop"
	"context"
	"fmt"
	"path"
	"path/filepath"
	"unicode/utf8"
)

const (
	persistedOutputOpen  = "<persisted-output>"
	persistedOutputClose = "</persisted-output>"
)

// persistRelDir 超大工具结果在工作区内的落盘目录（相对工作区根）。
const persistRelDir = ".autoai/tool-results"

// PersistIfLarge 对齐 TS processToolResultBlock：超大结果经工作空间写到工作区 .autoai/tool-results/<toolUseId>.txt，
// 模型只看到预览与执行目标上的绝对路径，需要全文时用 Read / Bash 按该路径读取。
// Read 自限行数，不落盘（避免循环 Read）；写入失败时原样返回全文。
func PersistIfLarge(ctx context.Context, desk desktop.Desktop, toolName, toolUseID, content string) string {
	if toolName == "Read" || desk == nil || toolUseID == "" {
		return content
	}
	if utf8.RuneCountInString(content) <= defaultPersistChars {
		return content
	}
	rel := path.Join(persistRelDir, toolUseID+".txt")
	if err := desk.Write(ctx, rel, []byte(content)); err != nil {
		return content
	}
	shown := path.Join(filepath.ToSlash(desk.WorkspaceRoot()), rel)
	preview := content
	if len(preview) > persistPreviewBytes {
		preview = preview[:persistPreviewBytes]
	}
	return fmt.Sprintf("%s\nOutput too large (%d chars). Full output saved to: %s\n\nPreview (first %d bytes):\n%s\n...\n%s",
		persistedOutputOpen, utf8.RuneCountInString(content), shown, persistPreviewBytes, preview, persistedOutputClose)
}
