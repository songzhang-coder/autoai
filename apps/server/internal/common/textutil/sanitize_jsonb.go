package textutil

import (
	"strings"
)

// SanitizeJSONValue 递归清理 JSON 值中的 NUL 字符。
// 业务逻辑：encoding/json 会把 '\x00' 编成 \u0000，而 PostgreSQL jsonb 拒绝该转义并返回 22P05。
func SanitizeJSONValue(value any) any {
	switch v := value.(type) {
	case string:
		if !strings.ContainsRune(v, 0) {
			return v
		}
		return strings.ReplaceAll(v, "\x00", "")
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = SanitizeJSONValue(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = SanitizeJSONValue(item)
		}
		return out
	default:
		return value
	}
}
