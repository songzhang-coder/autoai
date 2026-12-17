package channel

import (
	"context"
	"errors"
	"runtime"
	"strings"

	"autoai/agent/internal/runner"
)

func callerFunc(skip int) string {
	pc, _, _, ok := runtime.Caller(skip + 1)
	if !ok {
		return ""
	}
	fn := runtime.FuncForPC(pc)
	if fn == nil {
		return ""
	}
	name := fn.Name()
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	return name
}

func mergeStringMaps(base map[string]string, overlay map[string]string) map[string]string {
	out := map[string]string{}
	for key, value := range base {
		out[key] = value
	}
	for key, value := range overlay {
		out[key] = value
	}
	return out
}

// isUserPromptCancel 识别用户终止导致的 CallStream 结束，与超时失败区分。
func isUserPromptCancel(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return true
	}
	return strings.Contains(err.Error(), "prompt 已取消")
}

// truncateErrText 把错误文本截断到 max 个字符，供日志与 closeRunner 原因使用。
func truncateErrText(err error, max int) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if max > 0 && len(text) > max {
		return text[:max]
	}
	return text
}

// shouldRetryCursorPromptOnDeadRunner 判断本轮 prompt 能否用冷启动的 runner 整轮重发。
// 只有 Cursor ACP、一个事件都没派发（说明首帧没送达）、且失败原因是 runner 已退出时才重发。
func shouldRetryCursorPromptOnDeadRunner(dispatched bool, kind runner.BackendKind, err error, ctxDone bool) bool {
	if err == nil || dispatched || ctxDone {
		return false
	}
	if kind != runner.BackendCursorACP {
		return false
	}
	return runner.IsProcessGoneError(err)
}

// NormalizeSessionID 将 URL 或调用方传入的 sessionId 整理成存储键。
func NormalizeSessionID(raw string) string {
	return strings.TrimSpace(raw)
}
