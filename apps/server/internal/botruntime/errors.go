package botruntime

import (
	"errors"
	"strings"
)

var (
	// ErrAppendUnsupported 主模型不是 Realtime（与语音同一协议族）。
	ErrAppendUnsupported = errors.New("快速模式需要主 bot 使用 Realtime 模型（与语音同一协议）；请更换主 bot 模型或关闭快速模式")
	errDriverClosed      = errors.New("fast append driver closed")
)

// IsRealtimeSessionDead 粘连 WS / duplex 会话已不可用：下一轮应重新拨号。
func IsRealtimeSessionDead(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errDriverClosed) {
		return true
	}
	low := strings.ToLower(err.Error())
	for _, needle := range []string{
		"broken pipe",
		"connection reset",
		"use of closed network connection",
		"websocket: close",
		"i/o timeout",
		"deadline exceeded",
		"response is not active",
		"requires an active response",
		"another response is active",
		"cannot reserve options",
		"cannot change instructions",
		"realtime empty response",
		"function_call_output already exists",
		"no live replica",
		"upstream realtime 未就绪",
		"upstream realtime 服务异常",
		"上游 realtime 未就绪",
		"上游 realtime 服务异常",
	} {
		if strings.Contains(low, needle) {
			return true
		}
	}
	return false
}
