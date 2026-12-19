package store

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"autoai/agent/internal/common/wsx"
)

// DecodeSessionEnvelopes 将 DB payload 还原为标准 v3 envelope。
func DecodeSessionEnvelopes(records []SessionEventRecord) ([]wsx.Envelope, error) {
	envelopes := make([]wsx.Envelope, 0, len(records))
	for _, record := range records {
		var envelope wsx.Envelope
		if err := json.Unmarshal([]byte(record.PayloadJSON), &envelope); err != nil {
			return nil, err
		}
		envelopes = append(envelopes, envelope)
	}
	return envelopes, nil
}

// compactedReplaySlot 是折叠后的单条最终消息，附带 UI 回放所需的 delta 元数据。
type compactedReplaySlot struct {
	Message          map[string]any
	ScheduledTrigger bool
	Beat             string
	MessageStage     string
	AgentName        string
	TurnID           string
	RunID            string
	// Index 是该消息在所属 run 内的下标（前端按 run buffer 应用）。
	Index        int
	Timestamp    time.Time
	ContextUsage any
	SessionUsage any
}

// RebuildSessionMessages 从 conversation.delta 重建主 run 最终消息数组（供执行器 / usage 回退）。
// 子 agent run 有独立 index 空间，不得并入 main。
func RebuildSessionMessages(records []SessionEventRecord) ([]map[string]any, error) {
	byRun, err := rebuildCompactedReplaySlotsByRun(records)
	if err != nil {
		return nil, err
	}
	mainSlots := nonEmptyReplaySlots(byRun["main"])
	messages := make([]map[string]any, 0, len(mainSlots))
	for _, slot := range mainSlots {
		messages = append(messages, slot.Message)
	}
	return messages, nil
}

// ContextCheckpointEvent 是 agentloop 改写模型上下文（/clear、压缩）时落库的事件：
// data.fromIndex 之前的 main 槽位由 data.messages 代替进入模型上下文；展示历史不受影响。
const ContextCheckpointEvent = "context.checkpoint"

// RuntimeContext 是冷启动会话的模型上下文。
type RuntimeContext struct {
	Messages []map[string]any
	// NextIndex main run 下一条记录的下标（含缺口的真实槽位数）。
	NextIndex int
}

// RebuildRuntimeContext 冷启动上下文 = 最后一个检查点的 messages + 其 fromIndex 起的 main 非空槽位。
// NextIndex 取「折叠槽位数」与「最后检查点 fromIndex」的较大值，保证协议切换 / 仅有检查点时也不会从 0 重写旧槽。
func RebuildRuntimeContext(records []SessionEventRecord) (RuntimeContext, error) {
	byRun, err := rebuildCompactedReplaySlotsByRun(records)
	if err != nil {
		return RuntimeContext{}, err
	}
	main := byRun["main"]
	out := RuntimeContext{NextIndex: len(main)}
	from := 0
	checkpointFrom := 0
	for _, record := range records {
		if record.EventType != ContextCheckpointEvent {
			continue
		}
		var envelope wsx.Envelope
		if err := json.Unmarshal([]byte(record.PayloadJSON), &envelope); err != nil {
			return RuntimeContext{}, err
		}
		data, _ := envelope.Data.(map[string]any)
		index, ok := intFromJSONNumber(data["fromIndex"])
		if !ok || index < 0 {
			return RuntimeContext{}, errors.New("context.checkpoint fromIndex must be non-negative number")
		}
		raw, _ := data["messages"].([]any)
		base := make([]map[string]any, 0, len(raw))
		for _, item := range raw {
			if msg, ok := item.(map[string]any); ok && msg != nil {
				base = append(base, msg)
			}
		}
		from = index
		if index > checkpointFrom {
			checkpointFrom = index
		}
		out.Messages = base
	}
	if from > len(main) {
		from = len(main)
	}
	for _, slot := range nonEmptyReplaySlots(main[from:]) {
		out.Messages = append(out.Messages, slot.Message)
	}
	if out.Messages == nil {
		out.Messages = []map[string]any{}
	}
	if out.NextIndex < checkpointFrom {
		out.NextIndex = checkpointFrom
	}
	return out, nil
}

// RebuildMainSlots 折叠 main run 的 conversation.delta；下标即 delta 的 index，缺口空槽为 nil。
func RebuildMainSlots(records []SessionEventRecord) ([]map[string]any, error) {
	byRun, err := rebuildCompactedReplaySlotsByRun(records)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, len(byRun["main"]))
	for i, slot := range byRun["main"] {
		out[i] = slot.Message
	}
	return out, nil
}

// nonEmptyReplaySlots 去掉 index 缺口填充的空槽，保留真实消息及其 per-run Index。
func nonEmptyReplaySlots(slots []compactedReplaySlot) []compactedReplaySlot {
	if len(slots) == 0 {
		return slots
	}
	out := make([]compactedReplaySlot, 0, len(slots))
	for _, slot := range slots {
		if slot.Message == nil {
			continue
		}
		out = append(out, slot)
	}
	return out
}

// padReplaySlotsThrough 将 run 槽位补齐到 index（含），供乱序/缺口 delta 对齐下标。
func padReplaySlotsThrough(slots []compactedReplaySlot, index int, runID string, ts time.Time) []compactedReplaySlot {
	for len(slots) <= index {
		slots = append(slots, compactedReplaySlot{
			RunID:     runID,
			Index:     len(slots),
			Timestamp: ts,
		})
	}
	return slots
}

// deltaRunID 是 envelope 所在的 run；空串归到 main。
func deltaRunID(envelope wsx.Envelope) string {
	if runID := strings.TrimSpace(envelope.RunID); runID != "" {
		return runID
	}
	return "main"
}

// deltaSlotFromEnvelope 把一条 conversation.delta 解成回放槽位与动作。
// 非 delta 事件返回 ok=false；message_removed 只带回下标，供调用方按下标删除。
func deltaSlotFromEnvelope(envelope wsx.Envelope) (action string, slot compactedReplaySlot, ok bool, err error) {
	data, isObject := envelope.Data.(map[string]any)
	if !isObject {
		data = map[string]any{}
	}
	switch envelope.Type {
	case "item.started":
		action = "message_added"
	case "item.completed":
		// completed 覆盖同 index（等同旧 message_updated 终态）。
		action = "message_updated"
	case "item.removed":
		action = "message_removed"
	case "conversation.delta":
		action = strings.TrimSpace(stringFromAny(data["action"]))
		if action == "" {
			return "", compactedReplaySlot{}, false, errors.New("conversation.delta action is required")
		}
	default:
		return "", compactedReplaySlot{}, false, nil
	}
	index, hasIndex := intFromJSONNumber(data["index"])
	if !hasIndex {
		return "", compactedReplaySlot{}, false, errors.New("timeline index must be number")
	}
	if index < 0 {
		return "", compactedReplaySlot{}, false, errors.New("timeline index must be non-negative")
	}
	slot = compactedReplaySlot{Index: index, RunID: deltaRunID(envelope)}
	if action == "message_removed" {
		return action, slot, true, nil
	}
	message, isObject := data["message"].(map[string]any)
	if !isObject || message == nil {
		// item.started 可无 message；跳过不占槽。
		if envelope.Type == "item.started" {
			return "", compactedReplaySlot{}, false, nil
		}
		return "", compactedReplaySlot{}, false, errors.New("timeline message must be object")
	}
	slot.Message = message
	slot.ScheduledTrigger = boolFromAny(data["scheduledTrigger"])
	slot.Beat = strings.TrimSpace(stringFromAny(data["beat"]))
	slot.MessageStage = strings.TrimSpace(stringFromAny(data["messageStage"]))
	if slot.MessageStage == "" {
		slot.MessageStage = itemKindToStage(stringFromAny(data["itemKind"]))
	}
	slot.AgentName = strings.TrimSpace(envelope.AgentName)
	slot.TurnID = strings.TrimSpace(envelope.TurnID)
	slot.Timestamp = envelope.Timestamp
	slot.ContextUsage = data["contextUsage"]
	slot.SessionUsage = data["sessionUsage"]
	return action, slot, true, nil
}

func itemKindToStage(kind string) string {
	switch strings.TrimSpace(kind) {
	case "tool_use":
		return "tool_call"
	case "tool_result":
		return "tool_result"
	default:
		return "normal"
	}
}

// decodeDeltaPayloads 只解码给定 payload；返回其中的回放槽位（跳过 remove）。
func decodeDeltaSlots(payloads []string) ([]compactedReplaySlot, error) {
	slots := make([]compactedReplaySlot, 0, len(payloads))
	for _, raw := range payloads {
		var envelope wsx.Envelope
		if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
			return nil, err
		}
		action, slot, ok, err := deltaSlotFromEnvelope(envelope)
		if err != nil {
			return nil, err
		}
		if !ok || action == "message_removed" {
			continue
		}
		slots = append(slots, slot)
	}
	return slots, nil
}

// decodeSessionPayloads 解码一组历史事件 payload。
func decodeSessionPayloads(payloads []string) ([]wsx.Envelope, error) {
	envelopes := make([]wsx.Envelope, 0, len(payloads))
	for _, raw := range payloads {
		var envelope wsx.Envelope
		if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
			return nil, err
		}
		envelopes = append(envelopes, envelope)
	}
	return envelopes, nil
}

// rebuildCompactedReplaySlotsByRun 将原始 delta 按 runId 分桶折叠；各 run 独立 index 空间。
func rebuildCompactedReplaySlotsByRun(records []SessionEventRecord) (map[string][]compactedReplaySlot, error) {
	envelopes, err := DecodeSessionEnvelopes(records)
	if err != nil {
		return nil, err
	}
	byRun := map[string][]compactedReplaySlot{}
	for _, envelope := range envelopes {
		action, slot, ok, err := deltaSlotFromEnvelope(envelope)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		runID, index := slot.RunID, slot.Index
		slots := byRun[runID]
		if action == "message_removed" {
			// 与前端一致：越界 remove 忽略，避免历史脏数据堵死整页回放。
			if index >= len(slots) {
				continue
			}
			slots = append(slots[:index], slots[index+1:]...)
			for i := index; i < len(slots); i++ {
				slots[i].Index = i
			}
			byRun[runID] = slots
			continue
		}
		switch action {
		case "message_added":
			// 缺口/乱序时先 pad 再写入，对齐前端 ChatTranscriptStore.padThrough，避免整页回放失败。
			if index > len(slots) {
				slots = padReplaySlotsThrough(slots, index-1, runID, envelope.Timestamp)
			}
			if index == len(slots) {
				slots = append(slots, slot)
			} else {
				slots = append(slots[:index], append([]compactedReplaySlot{slot}, slots[index:]...)...)
				for i := index; i < len(slots); i++ {
					slots[i].Index = i
				}
			}
		case "message_updated":
			if index >= len(slots) {
				slots = padReplaySlotsThrough(slots, index, runID, envelope.Timestamp)
			}
			slots[index] = slot
		default:
			return nil, errors.New("conversation.delta action is unsupported")
		}
		byRun[runID] = slots
	}
	return byRun, nil
}

// CompactSlotsToHistoryMessages 将折叠槽位转为有序历史快照（非 delta 语义）。
// 数组顺序即渲染顺序；index 仅用于与实时流对齐 run buffer 槽位。
func CompactSlotsToHistoryMessages(slots []compactedReplaySlot) []map[string]any {
	out := make([]map[string]any, 0, len(slots))
	for _, slot := range slots {
		if slot.Message == nil {
			continue
		}
		runID := strings.TrimSpace(slot.RunID)
		if runID == "" {
			runID = "main"
		}
		index := slot.Index
		if index < 0 {
			index = 0
		}
		ts := slot.Timestamp
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		item := map[string]any{
			"runId":   runID,
			"index":   index,
			"message": slot.Message,
			"ts":      ts.UTC().Format(time.RFC3339Nano),
		}
		if stage := strings.TrimSpace(slot.MessageStage); stage != "" {
			item["messageStage"] = stage
		}
		if slot.ScheduledTrigger {
			item["scheduledTrigger"] = true
		}
		if beat := strings.TrimSpace(slot.Beat); beat != "" {
			item["beat"] = beat
		}
		if agent := strings.TrimSpace(slot.AgentName); agent != "" {
			item["agentName"] = agent
		}
		if turnID := strings.TrimSpace(slot.TurnID); turnID != "" {
			item["turnId"] = turnID
		}
		if slot.ContextUsage != nil {
			item["contextUsage"] = slot.ContextUsage
		}
		out = append(out, item)
	}
	return out
}

func boolFromAny(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	default:
		return false
	}
}

func stringFromAny(value any) string {
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	return ""
}

func intFromJSONNumber(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		return int(typed), true
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case json.Number:
		n, err := typed.Int64()
		if err != nil {
			return 0, false
		}
		return int(n), true
	default:
		return 0, false
	}
}
