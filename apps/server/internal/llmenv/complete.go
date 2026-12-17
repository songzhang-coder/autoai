package llmenv

import (
	"strings"
)

// ResolveChatCompletionsURL 解析 OpenAI-compatible chat/completions endpoint。
func ResolveChatCompletionsURL(baseURL string) string {
	normalized := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if normalized == "" {
		return ""
	}
	if strings.Contains(normalized, "/chat/completions") {
		return normalized
	}
	if strings.HasSuffix(normalized, "/v1") {
		return normalized + "/chat/completions"
	}
	return normalized + "/v1/chat/completions"
}

// ResolveAnthropicMessagesURL 解析 Anthropic messages endpoint。
func ResolveAnthropicMessagesURL(baseURL string) string {
	normalized := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if normalized == "" {
		return ""
	}
	if strings.Contains(normalized, "/messages") {
		return normalized
	}
	if strings.HasSuffix(normalized, "/v1") {
		return normalized + "/messages"
	}
	return normalized + "/v1/messages"
}
