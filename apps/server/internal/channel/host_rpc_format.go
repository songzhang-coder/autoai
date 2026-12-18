package channel

import (
	"strings"
	"time"

	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
)

// formDeliverySession 长任务上的表单改到本尊会话：待决策记在本尊，channel.reply 才能进已绑定的IM通道。
func formDeliverySession(sessionID, assistantID string, longTask bool) string {
	assistantID = strings.TrimSpace(assistantID)
	if !longTask || assistantID == "" || assistantID == sessionID {
		return sessionID
	}
	return assistantID
}

func formReplySession(sessionID, assistantID string, longTask bool, data map[string]any) string {
	kind := strings.ToLower(strings.TrimSpace(stringValue(data["kind"], "")))
	if kind != tools.ReplyKindForm {
		return sessionID
	}
	return formDeliverySession(sessionID, assistantID, longTask)
}

func formEventSession(sessionID, assistantID, event string, longTask bool) string {
	if strings.TrimSpace(event) != "decide.add" {
		return sessionID
	}
	return formDeliverySession(sessionID, assistantID, longTask)
}

func scheduledRunID(out map[string]any) string {
	if out == nil {
		return ""
	}
	id, _ := out["runId"].(string)
	return strings.TrimSpace(id)
}

func pageSessionRows(rows []store.SessionSummaryRecord, limit, offset int) []store.SessionSummaryRecord {
	if offset > len(rows) {
		return []store.SessionSummaryRecord{}
	}
	rows = rows[offset:]
	if limit > 0 && limit < len(rows) {
		rows = rows[:limit]
	}
	return rows
}

func sessionSummaryItem(summary store.SessionSummaryRecord, running bool, env map[string]string) map[string]any {
	title := strings.TrimSpace(summary.Title)
	customTitle, aiTitle := "", ""
	if title != "" {
		if strings.EqualFold(strings.TrimSpace(summary.TitleSource), store.TitleSourceUser) {
			customTitle = title
		} else {
			aiTitle = title
		}
	}
	item := map[string]any{
		"id":           summary.SessionID,
		"userId":       summary.OwnerUserID,
		"botId":        store.NormalizeSessionBotID(summary.BotID),
		"customTitle":  customTitle,
		"aiTitle":      aiTitle,
		"firstPrompt":  summary.FirstPrompt,
		"createdAt":    sessionTimeMillis(summary.CreatedAt),
		"lastModified": sessionTimeMillis(summary.UpdatedAt),
		"eventCount":   summary.EventCount,
		"status":       summary.Status,
		"lastError":    summary.LastError,
		"running":      running,
	}
	for k, v := range kernel.SessionTagFields(env) {
		item[k] = v
	}
	return item
}

func sessionTimeMillis(raw string) any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t.UnixMilli()
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UnixMilli()
	}
	return nil
}

// channelReplyDelivers 判断这条 channel.reply 是否算对用户开口（IM 会画出来）。
func channelReplyDelivers(data map[string]any) bool {
	kind := strings.ToLower(strings.TrimSpace(stringValue(data["kind"], "")))
	switch kind {
	case tools.ReplyKindText:
		return strings.TrimSpace(stringValue(data["text"], "")) != ""
	case tools.ReplyKindImage, tools.ReplyKindVideo, tools.ReplyKindAudio, tools.ReplyKindFile:
		return strings.TrimSpace(stringValue(data["path"], "")) != "" || strings.TrimSpace(stringValue(data["absPath"], "")) != ""
	case tools.ReplyKindForm:
		return true
	default:
		return false
	}
}
