package channel

import (
	"strings"
	"time"

	"autoai/agent/internal/common/wsx"

	"github.com/google/uuid"
)

// translateACPUpdate 将标准 ACP session/update 转换为前端 v4 信封。
func (m *Manager) translateACPUpdate(sessionID string, userID string, params map[string]any) []wsx.Envelope {
	update, ok := params["update"].(map[string]any)
	if !ok {
		return nil
	}
	sessionUpdate, _ := update["sessionUpdate"].(string)
	runID := "main"
	turnID := ""
	base := func(kind string, eventType string, data any, artifacts any) wsx.Envelope {
		env := wsx.Envelope{
			ProtocolVersion: wsx.ProtocolVersion,
			EventID:         uuid.NewString(),
			SessionID:       sessionID,
			TurnID:          turnID,
			RunID:           runID,
			Seq:             m.nextSeq(sessionID),
			Timestamp:       time.Now().UTC(),
			OwnerUserID:     userID,
			Kind:            kind,
			Type:            eventType,
			Data:            data,
		}
		if artifacts != nil {
			env.Artifacts = artifacts
		}
		return env
	}
	switch sessionUpdate {
	case "agent_message_chunk", "user_message_chunk":
		text := contentBlockText(update["content"])
		if sessionUpdate == "user_message_chunk" {
			if m.hasACPUserEmitted(sessionID) {
				return nil
			}
			m.addACPUsageText(sessionID, text, false)
			action, index := m.beginACPUserMessage(sessionID)
			itemID := uuid.NewString()
			msg := acpTranscriptMessage("user", text)
			if action == "message_added" {
				return []wsx.Envelope{base("delta", TypeItemStarted, map[string]any{
					"itemId": itemID, "index": index, "itemKind": "user", "message": msg,
				}, nil), base("delta", TypeItemCompleted, map[string]any{
					"itemId": itemID, "index": index, "itemKind": "user", "message": msg,
				}, nil)}
			}
			return []wsx.Envelope{base("delta", TypeItemCompleted, map[string]any{
				"itemId": itemID, "index": index, "itemKind": "user", "message": msg,
			}, nil)}
		}
		// chunk 增量累积；首片 item.started，中间 item.delta（不落库），工具/终态前 item.completed。
		m.markSteerSeenModel(sessionID)
		m.addACPUsageText(sessionID, text, true)
		first, index, itemID, full := m.beginOrUpdateACPAssistant(sessionID, text)
		if !m.acpAssistantShouldPush(sessionID, text, first) {
			return nil
		}
		if first {
			// 与 agentloop TextStart 对齐：正文首片点亮状态行「回复中」。
			return []wsx.Envelope{
				base("delta", TypeTurnProgress, map[string]any{"phase": "streaming"}, nil),
				base("delta", TypeItemStarted, map[string]any{
					"itemId": itemID, "index": index, "itemKind": "assistant",
					"message": acpTranscriptMessage("assistant", full),
				}, nil),
			}
		}
		return []wsx.Envelope{base("delta", TypeItemDelta, map[string]any{
			"itemId": itemID, "index": index, "text": full,
		}, nil)}
	case "agent_thought_chunk":
		held := m.takeACPAssistantHeldEnvelope(sessionID, userID, base)
		chunk := contentBlockText(update["content"])
		m.addACPUsageText(sessionID, chunk, true)
		text := m.appendACPThoughtChunk(sessionID, chunk)
		data := map[string]any{"phase": "thinking"}
		if text != "" {
			data["text"] = text
		}
		out := held
		out = append(out, base("delta", TypeTurnProgress, data, nil))
		return out
	case "tool_call", "tool_call_update":
		if sessionUpdate == "tool_call" {
			m.markSteerSeenModel(sessionID)
		}
		held := m.takeACPAssistantHeldEnvelope(sessionID, userID, base)
		rest := m.translateACPToolCall(sessionID, userID, sessionUpdate, update, base)
		if len(held) == 0 {
			return rest
		}
		return append(held, rest...)
	case "usage_update":
		contextUsage := m.applyACPUsageUpdate(sessionID, update)
		if contextUsage == nil {
			return nil
		}
		data := map[string]any{"contextUsage": contextUsage}
		if sessionUsage := m.acpSessionUsageSnapshot(sessionID); sessionUsage != nil {
			data["sessionUsage"] = sessionUsage
		}
		return []wsx.Envelope{base("snapshot", TypeSessionSnapshot, data, nil)}
	case "current_mode_update":
		m.rejectCursorAgentModeDrift(sessionID, stringValue(update["currentModeId"], ""))
		return nil
	default:
		return nil
	}
}

// translateACPToolCall 将标准 ACP tool_call / tool_call_update 映射为 conversation.delta（tool_use/tool_result）+ tool.progress。
// Cursor ACP 结果主要在 rawOutput，content 常为嵌套 content/diff 块；必须按协议字段展开后 UI 才能展示参数与输出。
func (m *Manager) translateACPToolCall(
	sessionID, userID, sessionUpdate string,
	update map[string]any,
	base func(kind string, eventType string, data any, artifacts any) wsx.Envelope,
) []wsx.Envelope {
	toolCallID := stringValue(update["toolCallId"], "")
	if toolCallID == "" {
		return nil
	}
	// 模型 SwitchMode：Cursor ACP 侧已自动批准，立刻排队拉回用户选定模式。
	if strings.EqualFold(strings.TrimSpace(stringValue(update["kind"], "")), "switch_mode") {
		m.enforceCursorUserMode(sessionID)
	}
	toolName := acpToolDisplayName(update)
	// 首包常有 kind=edit→Edit；后续只带 path 的 update 会算出 tool，不能盖掉已归一短名。
	toolName = acpPreferToolName(m.acpActiveToolName(sessionID, toolCallID), toolName)
	status := stringValue(update["status"], "")
	outputTail := acpToolResultText(update)
	envs := make([]wsx.Envelope, 0, 3)
	_, hasToolUse := m.lookupACPToolUse(sessionID, toolCallID)
	_, hasRawInput := update["rawInput"]
	_, hasInput := update["input"]
	_, hasLocations := update["locations"]
	// Cursor Edit/Read 常在后续 update 才带 locations 或 content.diff.path，无 rawInput；
	// 若不据此回填 tool_use，UI 会一直显示空参数 {}。
	hasContentPath := acpContentPath(update["content"]) != ""
	shouldEmitToolUse := sessionUpdate == "tool_call" || !hasToolUse || hasRawInput || hasInput || hasLocations || hasContentPath

	announceTools := false
	if sessionUpdate == "tool_call" {
		// 工具打断当前文本气泡，避免后续 chunk 继续往旧 assistant 槽追加。
		m.closeACPAssistantText(sessionID)
		_ = m.markACPToolStarted(sessionID, toolCallID, toolName)
		announceTools = status != "completed" && status != "cancelled"
		m.ensureACPToolProgressTicker(sessionID, userID)
	} else if status == "pending" || status == "in_progress" {
		announceTools = m.markACPToolStarted(sessionID, toolCallID, toolName)
		m.ensureACPToolProgressTicker(sessionID, userID)
	}
	m.updateACPToolProgress(sessionID, toolCallID, toolName, outputTail)
	// 工具次数与文件变更一并落盘，列表只读快照。
	if announceTools || sessionUpdate == "tool_call" {
		m.noteSessionToolUse(sessionID, userID, toolCallID)
	}
	m.noteACPFileChange(sessionID, userID, update, toolName)

	// 与 agentloop emitProgress(executing_tools) 对齐：状态行权威走 turn.progress。
	if announceTools {
		phase := map[string]any{"phase": "executing_tools"}
		if name := strings.TrimSpace(toolName); name != "" {
			phase["toolName"] = name
		}
		envs = append(envs, base("delta", TypeTurnProgress, phase, nil))
	}

	if shouldEmitToolUse {
		input := acpToolInput(update)
		action, index := m.beginOrUpdateACPToolUse(sessionID, toolCallID)
		if action == "message_added" {
			if tokens := estimateACPTokensAny(input); tokens > 0 {
				m.addACPUsageTokens(sessionID, 0, tokens)
			}
		}
		msg := acpToolUseMessage(toolCallID, toolName, input, m.acpToolStartedAtRFC(sessionID, toolCallID))
		itemID := "tool-use:" + toolCallID
		data := map[string]any{
			"itemId": itemID, "index": index, "itemKind": "tool_use", "message": msg,
		}
		if contextUsage := m.acpContextUsagePayload(sessionID); contextUsage != nil {
			data["contextUsage"] = contextUsage
		}
		if action == "message_added" {
			envs = append(envs, base("delta", TypeItemStarted, data, nil))
		}
		envs = append(envs, base("delta", TypeItemCompleted, data, nil))
	}

	elapsedSec := 0
	if status == "completed" || status == "cancelled" {
		elapsedMs := m.finishACPTool(sessionID, toolCallID)
		elapsedSec = elapsedMs / 1000
		raction, rindex := m.beginOrUpdateACPToolResult(sessionID, toolCallID)
		if raction == "message_added" {
			m.addACPUsageTokens(sessionID, estimateACPTokens(outputTail), 0)
		}
		msg := acpToolResultMessage(toolCallID, outputTail, status == "cancelled", elapsedMs)
		itemID := "tool-result:" + toolCallID
		data := map[string]any{
			"itemId": itemID, "index": rindex, "itemKind": "tool_result", "message": msg,
		}
		if contextUsage := m.acpContextUsagePayload(sessionID); contextUsage != nil {
			data["contextUsage"] = contextUsage
		}
		if sessionUsage := m.acpSessionUsageSnapshot(sessionID); sessionUsage != nil {
			data["sessionUsage"] = sessionUsage
		}
		if raction == "message_added" {
			envs = append(envs, base("delta", TypeItemStarted, data, nil))
		}
		envs = append(envs, base("delta", TypeItemCompleted, data, nil))
		m.closeACPAssistantText(sessionID)
	} else {
		elapsedSec = m.acpToolElapsedSeconds(sessionID, toolCallID)
	}

	envs = append(envs, base("delta", TypeToolProgress, map[string]any{
		"toolUseId":          toolCallID,
		"toolName":           toolName,
		"elapsedTimeSeconds": elapsedSec,
		"totalLines":         acpOutputLineCount(outputTail),
		"outputTail":         outputTail,
	}, nil))
	return envs
}

// contentBlockText 从单个 ACP content 块提取可读文本（text / 嵌套 content / diff）。
func contentBlockText(value any) string {
	block, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	switch stringValue(block["type"], "") {
	case "text", "":
		if text, ok := block["text"].(string); ok {
			return text
		}
		return ""
	case "content":
		// Cursor：{type:"content", content:{type:"text", text:"..."}}
		return contentBlockText(block["content"])
	case "diff":
		return acpDiffBlockText(block)
	default:
		return ""
	}
}

// contentBlocksText 将 ACP content 数组（或单块）展平为 UI 可读正文。
func contentBlocksText(value any) string {
	blocks, ok := value.([]any)
	if !ok {
		return contentBlockText(value)
	}
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if text := contentBlockText(block); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n")
}

func stringValue(value any, fallback string) string {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	return fallback
}

func numberValue(value any, fallback int) int {
	switch n := value.(type) {
	case int:
		return n
	case float64:
		return int(n)
	default:
		return fallback
	}
}
