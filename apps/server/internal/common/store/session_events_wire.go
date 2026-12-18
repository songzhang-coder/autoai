package store

import (
	"strings"

	"autoai/agent/internal/common/tooltitle"
	"autoai/agent/internal/common/wsx"
)

// 回放列表：用户/助手正文短预览；工具保留标题用短入参，结果/截图展开再拉 full。
const historyWireMaxTextRunes = 800
const historyWireToolInputRunes = 160

// 工具行标题优先字段（与前端 toolInputSummary / formatToolInputTitle 对齐；reason 最先）。
var historyWireToolTitleKeys = []string{
	"reason",
	"action", "title", "nodeId", "command", "pattern", "file_path", "path",
	"prompt", "description", "query", "url", "skill",
}

// SlimHistoryMessagesForWire 回放列表摘要：工具保留标题短入参，去掉结果/截图/thinking。
func SlimHistoryMessagesForWire(items []map[string]any) {
	for _, item := range items {
		if item == nil {
			continue
		}
		delete(item, "contextUsage")
		item["summary"] = true
		slimHistoryMessageNode(item["message"])
	}
}

func slimHistoryMessageNode(raw any) {
	msg, ok := raw.(map[string]any)
	if !ok || msg == nil {
		return
	}
	if inner, ok := msg["message"].(map[string]any); ok && inner != nil {
		slimHistoryContentValue(inner["content"])
	}
	slimHistoryContentValue(msg["content"])
}

func slimHistoryContentValue(raw any) {
	switch content := raw.(type) {
	case []any:
		for _, part := range content {
			slimHistoryContentBlock(part)
		}
	case []map[string]any:
		for _, part := range content {
			slimHistoryContentBlock(part)
		}
	}
}

func slimHistoryContentBlock(raw any) {
	block, ok := raw.(map[string]any)
	if !ok || block == nil {
		return
	}
	typ := strings.TrimSpace(stringValue(block["type"]))
	switch typ {
	case "tool_use":
		id := block["id"]
		name := block["name"]
		startedAt := block["startedAt"]
		// 列表标题：已有 title 优先（落库时写好的），否则从入参算（reason || 入参一行）。
		title := ""
		if existing, ok := block["title"].(string); ok {
			title = strings.TrimSpace(existing)
		}
		if title == "" {
			title = tooltitle.FromInput(block["input"])
		}
		input := slimToolUseInputForWire(block["input"])
		for k := range block {
			delete(block, k)
		}
		block["type"] = "tool_use"
		if id != nil {
			block["id"] = id
		}
		if name != nil {
			block["name"] = name
		}
		if title != "" {
			block["title"] = title
		}
		if startedAt != nil && strings.TrimSpace(stringValue(startedAt)) != "" {
			block["startedAt"] = startedAt
		}
		if input != nil {
			block["input"] = input
		}
	case "tool_result":
		toolUseID := block["tool_use_id"]
		isErr := block["is_error"]
		durationMs := block["durationMs"]
		for k := range block {
			delete(block, k)
		}
		block["type"] = "tool_result"
		if toolUseID != nil {
			block["tool_use_id"] = toolUseID
		}
		if isErr != nil {
			block["is_error"] = isErr
		}
		if durationMs != nil {
			block["durationMs"] = durationMs
		}
	case "thinking":
		block["thinking"] = ""
	case "text":
		if text, ok := block["text"].(string); ok {
			block["text"] = trimHistoryText(text, historyWireMaxTextRunes)
		}
	default:
		delete(block, "images")
		if source, ok := block["source"].(map[string]any); ok && source != nil {
			delete(source, "data")
			source["omitted"] = true
		}
		if text, ok := block["text"].(string); ok {
			block["text"] = trimHistoryText(text, historyWireMaxTextRunes)
		}
		if content, ok := block["content"].(string); ok {
			block["content"] = trimHistoryText(content, historyWireMaxTextRunes)
		}
	}
}

// flattenHistoryMCPEnvelope Cursor ACP 信封 → 扁平入参（与 tools.FlattenMCPEnvelope 同口径）。
func flattenHistoryMCPEnvelope(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	nested, ok := input["args"].(map[string]any)
	if !ok || len(nested) == 0 {
		return input
	}
	for k := range input {
		switch k {
		case "args", "providerIdentifier", "toolName":
			continue
		default:
			return input
		}
	}
	return nested
}

// slimToolUseInputForWire 只留标题字段并截断字符串，去掉 Write/Edit 大正文等。
func slimToolUseInputForWire(raw any) map[string]any {
	input, ok := raw.(map[string]any)
	if !ok || input == nil {
		return nil
	}
	input = flattenHistoryMCPEnvelope(input)
	// 有 reason 时折叠标题只用它，与前端一致。
	if reason, ok := input["reason"].(string); ok {
		if trimmed := strings.TrimSpace(reason); trimmed != "" {
			return map[string]any{"reason": trimHistoryText(trimmed, historyWireToolInputRunes)}
		}
	}
	out := make(map[string]any, 4)
	for _, key := range historyWireToolTitleKeys {
		if key == "reason" {
			continue
		}
		v, exists := input[key]
		if !exists {
			continue
		}
		if s, ok := v.(string); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				out[key] = trimHistoryText(trimmed, historyWireToolInputRunes)
			}
			continue
		}
		out[key] = v
	}
	for _, key := range []string{"args", "files"} {
		arr, ok := input[key].([]any)
		if !ok || len(arr) == 0 {
			continue
		}
		parts := make([]any, 0, len(arr))
		for i, item := range arr {
			if i >= 8 {
				break
			}
			s, ok := item.(string)
			if !ok {
				continue
			}
			parts = append(parts, trimHistoryText(s, 80))
		}
		if len(parts) > 0 {
			out[key] = parts
		}
	}
	if len(out) > 0 {
		return out
	}
	// 无优先字段时，挑几个短字符串键兜底，避免标题只剩工具名。
	for key, v := range input {
		if len(out) >= 4 {
			break
		}
		s, ok := v.(string)
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		out[key] = trimHistoryText(trimmed, historyWireToolInputRunes)
	}
	if len(out) == 0 {
		return map[string]any{}
	}
	return out
}

func trimHistoryText(text string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes]) + "…"
}

// LastHistoryContextUsage 取本页快照中最后一条带 contextUsage 的值（main 优先）。
// 注意：compact 槽位来自 conversation.delta，通常只有廉价总量、不含 categories。
func LastHistoryContextUsage(slots []compactedReplaySlot) any {
	var fallback any
	for i := len(slots) - 1; i >= 0; i-- {
		slot := slots[i]
		if slot.ContextUsage == nil || slot.Message == nil {
			continue
		}
		runID := strings.TrimSpace(slot.RunID)
		if runID == "" || runID == "main" {
			return slot.ContextUsage
		}
		if fallback == nil {
			fallback = slot.ContextUsage
		}
	}
	return fallback
}

// ContextUsageHasCategories 判断 contextUsage 是否携带可用分类明细。
func ContextUsageHasCategories(usage any) bool {
	return contextUsageHasCategories(usage)
}

// contextUsageHasCategories 判断 contextUsage 是否携带可用分类明细。
func contextUsageHasCategories(usage any) bool {
	row, ok := usage.(map[string]any)
	if !ok || row == nil {
		return false
	}
	for _, item := range contextUsageCategoryItems(row["categories"]) {
		cat, ok := item.(map[string]any)
		if !ok || cat == nil {
			continue
		}
		name := strings.TrimSpace(stringFromAny(cat["name"]))
		tokens, tokensOK := intFromJSONNumber(cat["tokens"])
		color := strings.TrimSpace(stringFromAny(cat["color"]))
		if name != "" && tokensOK && tokens > 0 && color != "" {
			return true
		}
	}
	return false
}

// contextUsageCategoryItems 兼容 JSON 回放的 []any 与内存态 []map[string]any。
func contextUsageCategoryItems(raw any) []any {
	switch typed := raw.(type) {
	case []any:
		return typed
	case []map[string]any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			if item == nil {
				continue
			}
			out = append(out, item)
		}
		return out
	default:
		return nil
	}
}

// LastDetailedSessionMetaContextUsage 取事件流中最后一条带分类明细的 session.meta contextUsage。
// 明细由 scheduleDetailedContextUsageEmit 异步写入；compact 槽位不会收录 session.meta。
func LastDetailedSessionMetaContextUsage(records []SessionEventRecord) any {
	envelopes, err := DecodeSessionEnvelopes(records)
	if err != nil {
		return nil
	}
	return lastDetailedContextUsage(envelopes)
}

// lastDetailedContextUsage 按时间先后扫一遍，保留最后一条带分类明细的 session.meta contextUsage。
func lastDetailedContextUsage(envelopes []wsx.Envelope) any {
	var last any
	for _, envelope := range envelopes {
		if envelope.Type != "session.meta" {
			continue
		}
		data, ok := envelope.Data.(map[string]any)
		if !ok || data == nil {
			continue
		}
		usage := data["contextUsage"]
		if contextUsageHasCategories(usage) {
			last = usage
		}
	}
	return last
}

// ResolveHistoryContextUsage 回放 Context 占用：优先带 categories 的 session.meta，否则退回 delta 廉价快照。
func ResolveHistoryContextUsage(records []SessionEventRecord, slots []compactedReplaySlot) any {
	if detailed := LastDetailedSessionMetaContextUsage(records); detailed != nil {
		return detailed
	}
	return LastHistoryContextUsage(slots)
}
