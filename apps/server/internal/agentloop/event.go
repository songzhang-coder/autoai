package agentloop

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// Event 是 loop 出站事件，语义对齐 TS SessionOutboundEvent。
type Event struct {
	Type   string
	Kind   string
	Data   map[string]any
	TurnID string
	RunID  string
}

// Sink 接收 loop 事件；实现方负责转成 WS v4 并落库。
type Sink func(Event) error

func (s *Session) emit(typ, kind string, data map[string]any) error {
	if s == nil || s.sink == nil {
		return nil
	}
	if data == nil {
		data = map[string]any{}
	}
	return s.sink(Event{
		Type:   typ,
		Kind:   kind,
		Data:   data,
		TurnID: s.turnID,
		RunID:  s.runID,
	})
}

func (s *Session) emitDelta(action, stage string, index int, message map[string]any) error {
	itemKind := stageToItemKind(stage, message)
	itemID := ""
	if message != nil {
		if id, ok := message["uuid"].(string); ok && id != "" {
			itemID = id
		}
	}
	if itemID == "" {
		itemID = uuidNew()
	}
	data := map[string]any{
		"itemId":   itemID,
		"index":    index,
		"itemKind": itemKind,
		"message":  message,
	}
	if usage := s.sessionUsageForEmit(); usage != nil {
		data["sessionUsage"] = usage
	}
	if contextUsage := s.contextUsageForEmit(); contextUsage != nil {
		data["contextUsage"] = contextUsage
	}
	switch action {
	case "message_removed":
		return s.emit("item.removed", "delta", map[string]any{"index": index})
	case "message_added":
		if err := s.emit("item.started", "delta", data); err != nil {
			return err
		}
		// 助手正文会继续 item.delta / emitItemCompleted；user/tool 立即收口。
		if stage == "normal" {
			role, _ := message["role"].(string)
			typ, _ := message["type"].(string)
			if role == "assistant" || typ == "assistant" {
				return nil
			}
		}
		return s.emit("item.completed", "delta", data)
	case "message_updated":
		if stage == "normal" {
			// 流式中间帧只推 text；收口由 emitItemCompleted。
			text := assistantTextFromMessage(message)
			return s.emit("item.delta", "delta", map[string]any{
				"itemId": itemID,
				"index":  index,
				"text":   text,
			})
		}
		return s.emit("item.completed", "delta", data)
	default:
		return s.emit("item.completed", "delta", data)
	}
}

func (s *Session) emitItemCompleted(index int, stage string, message map[string]any) error {
	itemKind := stageToItemKind(stage, message)
	itemID := ""
	if message != nil {
		if id, ok := message["uuid"].(string); ok && id != "" {
			itemID = id
		}
	}
	if itemID == "" {
		itemID = uuidNew()
	}
	data := map[string]any{
		"itemId":   itemID,
		"index":    index,
		"itemKind": itemKind,
		"message":  message,
	}
	if usage := s.sessionUsageForEmit(); usage != nil {
		data["sessionUsage"] = usage
	}
	if contextUsage := s.contextUsageForEmit(); contextUsage != nil {
		data["contextUsage"] = contextUsage
	}
	return s.emit("item.completed", "delta", data)
}

func stageToItemKind(stage string, message map[string]any) string {
	switch stage {
	case "tool_call":
		return "tool_use"
	case "tool_result":
		return "tool_result"
	default:
		if message != nil {
			if t, ok := message["type"].(string); ok && t != "" {
				return t
			}
			if t, ok := message["role"].(string); ok && t != "" {
				return t
			}
		}
		return "assistant"
	}
}

func assistantTextFromMessage(message map[string]any) string {
	if message == nil {
		return ""
	}
	content, _ := message["content"].([]any)
	var b strings.Builder
	for _, raw := range content {
		block, _ := raw.(map[string]any)
		if block == nil {
			continue
		}
		if block["type"] == "text" {
			if t, ok := block["text"].(string); ok {
				b.WriteString(t)
			}
		}
	}
	return b.String()
}

func uuidNew() string {
	return uuid.NewString()
}

const thinkingProgressMinInterval = 400 * time.Millisecond

// ContextCheckpointEvent 模型上下文被改写（/clear、压缩）时发出：fromIndex 之前的展示记录
// 由 messages 代替进入模型上下文。只落库，冷启动按「最后一个检查点 + 其后的展示记录」重建。
const ContextCheckpointEvent = "context.checkpoint"

func (s *Session) emitCheckpoint() error {
	messages := make([]any, 0, len(s.messages))
	for _, m := range s.messages {
		messages = append(messages, m.envelopeMap())
	}
	data := map[string]any{
		"fromIndex": s.nextIndex,
		"messages":  messages,
	}
	if contextUsage := s.contextUsageForEmit(); contextUsage != nil {
		data["contextUsage"] = contextUsage
	}
	return s.emit(ContextCheckpointEvent, "snapshot", data)
}

func (s *Session) emitProgress(phase, text, toolName string) error {
	if phase == "thinking" {
		// 状态条只需要 phase；累积全文曾把单轮推到上万条 / 几十 MB。
		text = ""
		now := time.Now()
		if s.progressPhase == "thinking" && !s.progressAt.IsZero() && now.Sub(s.progressAt) < thinkingProgressMinInterval {
			return nil
		}
		s.progressPhase = "thinking"
		s.progressAt = now
	} else {
		s.progressPhase = phase
		s.progressAt = time.Now()
	}
	data := map[string]any{"phase": phase}
	if text != "" {
		data["text"] = text
	}
	if toolName != "" {
		data["toolName"] = toolName
	}
	if contextUsage := s.contextUsageForEmit(); contextUsage != nil {
		data["contextUsage"] = contextUsage
	}
	return s.emit("turn.progress", "delta", data)
}

func (s *Session) emitTerminal(status, reason, resultText string) error {
	if s != nil {
		s.mu.Lock()
		s.lastTerminalStatus = strings.TrimSpace(status)
		s.lastTerminalReason = strings.TrimSpace(reason)
		s.mu.Unlock()
	}
	data := map[string]any{"status": status}
	if reason != "" {
		data["reason"] = reason
	}
	if resultText != "" {
		data["resultText"] = resultText
	}
	// 兜底收口未结算片段，避免中断时丢最后一段耗时。
	s.flushTimingSegment(0, 0)
	if usage := s.sessionUsageForEmit(); usage != nil {
		data["sessionUsage"] = usage
	}
	if contextUsage := s.contextUsageForEmit(); contextUsage != nil {
		data["contextUsage"] = contextUsage
	}
	return s.emit("turn.terminal", "terminal", data)
}

// sessionUsageForEmit 返回有信号的 camelCase sessionUsage；含进行中片段的实时墙钟。
func (s *Session) sessionUsageForEmit() map[string]any {
	if s == nil {
		return nil
	}
	usage := normalizeSessionUsageMap(s.sessionUsage)
	active := intFromUsage(usage["activeDurationMs"])
	api := intFromUsage(usage["apiDurationMs"])
	tool := intFromUsage(usage["toolDurationMs"])
	if !s.timingStartedAt.IsZero() {
		live := int(time.Since(s.timingStartedAt).Milliseconds())
		if live > 0 {
			active += live
			if s.timingKind == "tool" {
				tool += live
			} else {
				api += live
			}
		}
	}
	usage["activeDurationMs"] = active
	usage["apiDurationMs"] = api
	usage["toolDurationMs"] = tool
	if intFromUsage(usage["totalTokens"]) <= 0 && active <= 0 {
		return nil
	}
	return usage
}

// contextUsageForEmit 返回最近一次模型请求的占用快照（含分项）。
func (s *Session) contextUsageForEmit() map[string]any {
	if s == nil {
		return nil
	}
	if usage := cloneContextUsageMap(s.lastContextUsage); usage != nil {
		return usage
	}
	if s.lastAPIInputTokens <= 0 {
		return nil
	}
	return s.buildContextUsageSnapshot(s.lastAPIInputTokens)
}
