package channel

import (
	"context"
	"errors"

	"autoai/agent/internal/desktop"
)

// resolveCursorAgentBin 经 Desktop.EnsureCursorAgent 解析路径；各工作环境同一接口。
func resolveCursorAgentBin(ctx context.Context, desk desktop.Desktop) (string, error) {
	if desk == nil {
		return "", errors.New("desktop is required")
	}
	return desk.EnsureCursorAgent(ctx)
}
