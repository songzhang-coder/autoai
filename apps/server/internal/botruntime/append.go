package botruntime

import (
	"context"
	"strings"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/kernel"
)

// AppendKind 快机追加驱动种类。
const (
	AppendRealtime = "realtime"
	AppendNone     = "none"
)

// AppendTurn 一次增量续写请求：只带本轮新 input（及同轮 tool 结果），靠 Realtime 会话续写。
type AppendTurn struct {
	Instructions string
	Input        []llm.Message // 本轮新增（user / tool_result），非整包历史
	Tools        []llm.ToolSpec
	MaxTokens    int
	// SettleOnly 只回写 function_call_output，不 response.create（Reply 收口）。
	SettleOnly bool
}

// AppendResult 一次 response.create / 续写结果。
type AppendResult struct {
	ResponseID string
	Text       string
	ToolUses   []llm.Block // type=tool_use
	Err        error
}

// AppendDriver 服务商侧会话追加。
type AppendDriver interface {
	Kind() string
	// Append 只发送本轮增量；Realtime 会话挂在连接上，prevResponseID 忽略。
	Append(ctx context.Context, prevResponseID string, turn AppendTurn) AppendResult
	Close()
}

// sessionReopener 死连接上同轮重拨。
type sessionReopener interface {
	Reopen() error
}

// ResolveAppendKind 主 bot 为 Realtime 协议 → realtime；其余 → none。
// 与语音同一套：realtime / realtime-sts / openai-realtime / xai-realtime。
func ResolveAppendKind(protocol, baseURL string) string {
	_ = baseURL
	p := strings.ToLower(strings.TrimSpace(protocol))
	switch {
	case strings.Contains(p, "realtime"), p == "realtime-sts", p == "openai-realtime", p == "xai-realtime":
		return AppendRealtime
	default:
		return AppendNone
	}
}

// NewAppendDriver 按 kind 建驱动；非 Realtime 返回错误。
func NewAppendDriver(kind string, cfg llm.Config) (AppendDriver, error) {
	switch strings.TrimSpace(kind) {
	case AppendRealtime:
		return newRealtimeDriver(cfg)
	default:
		return nil, ErrAppendUnsupported
	}
}

// HandleFromEnv 读本尊追加句柄。
func HandleFromEnv(env map[string]string) (kind, prevID, convID string) {
	if env == nil {
		return "", "", ""
	}
	return strings.TrimSpace(env[kernel.KeyFastAppendKind]),
		strings.TrimSpace(env[kernel.KeyFastPreviousResponseID]),
		strings.TrimSpace(env[kernel.KeyFastConversationID])
}

// HandlePatch 写句柄；Realtime 不写 previous id，prev 置空。
func HandlePatch(kind, prevID, convID string) map[string]string {
	return map[string]string{
		kernel.KeyFastAppendKind:         strings.TrimSpace(kind),
		kernel.KeyFastPreviousResponseID: strings.TrimSpace(prevID),
		kernel.KeyFastConversationID:     strings.TrimSpace(convID),
	}
}

// ClearHandlePatch 关闭快速模式时清空句柄。
func ClearHandlePatch() map[string]string {
	return map[string]string{
		kernel.KeyFastAppendKind:         "",
		kernel.KeyFastPreviousResponseID: "",
		kernel.KeyFastConversationID:     "",
	}
}
