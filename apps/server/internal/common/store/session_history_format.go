package store

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"autoai/agent/internal/common/textutil"
	"autoai/agent/internal/common/wsx"
)

// sliceCompactedReplayRange 按消息下标计算分页窗口；默认取最近一页。
func sliceCompactedReplayRange(total, limit int, before, after string) (start, end int, hasMore bool, err error) {
	if total <= 0 {
		return 0, 0, false, nil
	}
	if limit <= 0 {
		return 0, 0, false, errors.New("compacted replay requires positive limit")
	}
	before = strings.TrimSpace(before)
	after = strings.TrimSpace(after)
	switch {
	case before != "":
		upper, parseErr := strconv.Atoi(before)
		if parseErr != nil || upper < 0 {
			return 0, 0, false, errors.New("compacted replay before must be a non-negative message index")
		}
		if upper > total {
			upper = total
		}
		start = upper - limit
		if start < 0 {
			start = 0
		}
		end = upper
		hasMore = start > 0
	case after != "":
		lower, parseErr := strconv.Atoi(after)
		if parseErr != nil || lower < -1 {
			return 0, 0, false, errors.New("compacted replay after must be a message index")
		}
		start = lower + 1
		if start < 0 {
			start = 0
		}
		if start > total {
			start = total
		}
		end = start + limit
		if end > total {
			end = total
		}
		hasMore = end < total
	default:
		start = total - limit
		if start < 0 {
			start = 0
		}
		end = total
		hasMore = start > 0
	}
	return start, end, hasMore, nil
}

// NormalizeTitleSource 收敛标题来源取值：未知来源一律按 AI 标题处理。
func NormalizeTitleSource(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case TitleSourceUser:
		return TitleSourceUser
	case TitleSourceFallback:
		return TitleSourceFallback
	default:
		return TitleSourceAI
	}
}

// 编号/列表开头：思考草稿被误写成标题的典型特征。
var titleLooksLikeDraftPattern = regexp.MustCompile(`^\s*(?:\d+[.、)）]|[-*•·])\s*`)

// SessionTitleNeedsRepair 判断存量标题是否是被误写的脏数据（模型思考草稿、超长原文片段…）。
// 业务语义：这类标题允许 AI 重新生成覆盖；合格标题保持稳定，不随每轮重写。
func SessionTitleNeedsRepair(title string) bool {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return true
	}
	if utf8.RuneCountInString(trimmed) > sessionTitleMaxRunes {
		return true
	}
	if strings.ContainsAny(trimmed, "\r\n") {
		return true
	}
	if strings.Contains(trimmed, "**") || strings.ContainsAny(trimmed, "#`") {
		return true
	}
	// 占位符/模板残留（模型照抄提示词）：例如 "<标题>」 这是标题"。
	if strings.ContainsAny(trimmed, "<>「」《》【】") {
		return true
	}
	return titleLooksLikeDraftPattern.MatchString(trimmed)
}

// SessionTitleSettled 判断会话标题是否已定：用户改过名，或已有合格的 AI 标题。
// 已定的会话 SetSessionAiTitle 不会再写入，调用方据此省掉标题模型调用。
// titleFromEnvelope 只认显式标题字段：customTitle=用户改名，aiTitle=模型生成。
// 不再抓取通用 "title"/"summary"——permission.request / cursor task 等事件里同名键会把
// 会话标题写成 "AskUserQuestion"、子任务描述之类的无关文本。
func titleFromEnvelope(envelope wsx.Envelope) (string, string) {
	data, ok := envelope.Data.(map[string]any)
	if !ok {
		return "", ""
	}
	if value := strings.TrimSpace(stringValue(data["customTitle"])); value != "" {
		return value, TitleSourceUser
	}
	if value := strings.TrimSpace(stringValue(data["aiTitle"])); value != "" {
		return value, TitleSourceAI
	}
	return "", ""
}

func firstPromptFromEnvelope(envelope wsx.Envelope) string {
	switch envelope.Type {
	case "item.started", "item.completed", "conversation.delta":
	default:
		return ""
	}
	data, ok := envelope.Data.(map[string]any)
	if !ok {
		return ""
	}
	message, ok := data["message"].(map[string]any)
	if !ok {
		return ""
	}
	kind := strings.TrimSpace(stringValue(data["itemKind"]))
	if kind == "" {
		kind = strings.TrimSpace(stringValue(message["type"]))
	}
	if kind != "user" {
		return ""
	}
	return trimSummaryText(messageBodyText(message), 200)
}

func errorFromEnvelope(envelope wsx.Envelope) string {
	if envelope.Type != "session.error" {
		return ""
	}
	data, ok := envelope.Data.(map[string]any)
	if !ok {
		return ""
	}
	return strings.TrimSpace(stringValue(data["message"]))
}

func statusFromEnvelope(envelope wsx.Envelope) string {
	switch envelope.Type {
	case "session.error":
		return SessionStatusFailed
	case "turn.terminal":
		data, ok := envelope.Data.(map[string]any)
		if !ok {
			return SessionStatusIdle
		}
		switch strings.TrimSpace(stringValue(data["status"])) {
		case "failed":
			return SessionStatusFailed
		case "cancelled", "canceled":
			// 停机取消保持 running，由 MarkSessionTurnIdle 写用户停止。
			return ""
		default:
			return SessionStatusIdle
		}
	default:
		return ""
	}
}

func messageBodyText(message map[string]any) string {
	body, _ := message["message"].(map[string]any)
	if body == nil {
		return ""
	}
	switch content := body["content"].(type) {
	case string:
		return normalizeSummaryText(content)
	case []any:
		parts := []string{}
		for _, item := range content {
			block, _ := item.(map[string]any)
			if block == nil || strings.TrimSpace(stringValue(block["type"])) == "tool_result" {
				continue
			}
			if text := strings.TrimSpace(stringValue(block["text"])); text != "" {
				parts = append(parts, text)
			}
		}
		return normalizeSummaryText(strings.Join(parts, " "))
	default:
		raw, _ := json.Marshal(content)
		return normalizeSummaryText(string(raw))
	}
}

func normalizeSummaryText(text string) string {
	return textutil.SanitizeUTF8(strings.TrimSpace(strings.Join(strings.Fields(text), " ")))
}

func trimSummaryText(text string, limit int) string {
	return textutil.TruncateRunes(text, limit)
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}
