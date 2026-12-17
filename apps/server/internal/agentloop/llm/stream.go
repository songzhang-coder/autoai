package llm

import (
	"context"
	"strings"
)

// ToolSpec 是发给模型的工具定义。
type ToolSpec struct {
	Name        string
	Description string
	InputSchema map[string]any
}

// Message 是 Transport 看到的对话消息（Anthropic 形状）。
type Message struct {
	Role    string
	Content []Block
}

// Block 是 text / tool_use / tool_result / thinking。
type Block struct {
	Type      string
	Text      string
	ID        string
	Name      string
	Input     map[string]any
	ToolUseID string
	Content   string
	IsError   bool
	Images    []Image
}

// Image 是 tool_result 附带的截图。
type Image struct {
	MIME   string
	Base64 string
}

// DefaultMaxTokens 对齐 TS getModelMaxOutputTokens 对未知模型的 default（MAX_OUTPUT_TOKENS_DEFAULT = 32_000）。
// GLM-5.x 思考模式要求 max_tokens 大于思考预算；8192 会被部分兼容网关打成 10183「服务异常」。
const DefaultMaxTokens = 32000

// StreamRequest 是一次流式模型调用。
type StreamRequest struct {
	Model     string
	System    string
	Messages  []Message
	Tools     []ToolSpec
	MaxTokens int
	// PreviousResponseID Responses 会话链：只传本轮 Messages 为增量 input。
	PreviousResponseID string
	// Instructions Responses 顶层 instructions（与 previous_response_id 搭配；不进 input 历史）。
	Instructions string
}

// Usage 是本次响应用量。
type Usage struct {
	InputTokens          int
	OutputTokens         int
	CacheReadTokens      int
	CacheCreationTokens  int
}

// StreamEvent 是统一内部流事件。
type StreamEvent struct {
	Kind        string // text_delta, thinking_delta, tool_start, tool_delta, tool_stop, usage, stop, error
	Text        string
	ToolID      string
	ToolName    string
	PartialJSON string
	Usage       Usage
	StopReason  string
	ResponseID  string // responses 链：response.completed 上的 id
	Err         error
}

// Streamer 流式调用 LLM。
type Streamer interface {
	Stream(ctx context.Context, req StreamRequest) (<-chan StreamEvent, error)
}

// Config 描述一次调用使用的服务商。
type Config struct {
	Protocol  string
	BaseURL   string
	APIKey    string
	AuthToken string
	Model     string
}

// NewStreamer 按协议创建 Transport。cursor 必须由 ACP 基座承接。
func NewStreamer(cfg Config) (Streamer, error) {
	protocol := strings.TrimSpace(cfg.Protocol)
	switch protocol {
	case "anthropic":
		return AnthropicStreamer{Config: cfg}, nil
	case "openai":
		return OpenAIStreamer{Config: cfg}, nil
	case "cursor":
		return nil, errCursorProtocol
	default:
		return nil, unsupportedProtocol(protocol)
	}
}

func stringFromAny(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

// rawStringFromAny 保留流式片段里的空格。compatible providers 常把单独一个空格作为一帧，
// TrimSpace 会丢掉，拼出 ls-la / echohello。
func rawStringFromAny(v any) string {
	s, _ := v.(string)
	return s
}
