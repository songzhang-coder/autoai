package channel

import (
	"encoding/json"
	"strings"
)

// prependTextToPromptPayload 把前缀写进 Cursor 可见的 prompt text，不改调用方用于 UI 回显的原文。
func prependTextToPromptPayload(payload []byte, prefix string) []byte {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" || len(payload) == 0 {
		return payload
	}
	var body map[string]any
	if json.Unmarshal(payload, &body) != nil || body == nil {
		return payload
	}
	text := strings.TrimSpace(promptTextFromPayload(payload))
	if text == "" {
		body["text"] = prefix
	} else if strings.Contains(text, prefix) {
		return payload
	} else {
		body["text"] = prefix + "\n\n" + text
	}
	out, err := json.Marshal(body)
	if err != nil {
		return payload
	}
	return out
}
