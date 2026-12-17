package channel

import "strings"

func jobBeat(job PromptJob) string {
	if beat := strings.TrimSpace(job.Beat); beat != "" {
		return beat
	}
	return metaString(job.Metadata, "beat")
}

// stampBeatOnEvent 调度轮用户条盖 beat：conversation.delta（旧）与 item.completed/started（AgentLoop 现网）。
func stampBeatOnEvent(evType string, data map[string]any, job PromptJob) map[string]any {
	switch strings.TrimSpace(evType) {
	case "conversation.delta", TypeItemCompleted, TypeItemStarted:
		return stampBeatDelta(data, job)
	default:
		return data
	}
}

func stampBeatDelta(data map[string]any, job PromptJob) map[string]any {
	beat := jobBeat(job)
	if beat == "" || data == nil {
		return data
	}
	// 只盖在真正的用户开口条上。tool_result 在协议里 message.type 也是 "user"，
	// 必须靠 itemKind（或正文块类型）区分，否则 wake 轮里每条工具回包都会变成空 Wake 短签。
	kind := strings.TrimSpace(stringFromAnyLocal(data["itemKind"]))
	if kind != "" && kind != "user" {
		return data
	}
	msg, _ := data["message"].(map[string]any)
	typ := strings.TrimSpace(stringFromAnyLocal(msg["type"]))
	if kind == "" && typ != "user" {
		return data
	}
	if messageHasToolResultBlock(msg) {
		return data
	}
	out := make(map[string]any, len(data)+2)
	for k, v := range data {
		out[k] = v
	}
	out["scheduledTrigger"] = true
	out["beat"] = beat
	return out
}

func stringFromAnyLocal(v any) string {
	s, _ := v.(string)
	return s
}

func messageHasToolResultBlock(msg map[string]any) bool {
	if msg == nil {
		return false
	}
	inner, _ := msg["message"].(map[string]any)
	if inner == nil {
		return false
	}
	content, _ := inner["content"].([]any)
	for _, raw := range content {
		block, _ := raw.(map[string]any)
		if block == nil {
			continue
		}
		if strings.TrimSpace(stringFromAnyLocal(block["type"])) == "tool_result" {
			return true
		}
	}
	return false
}

func metaString(meta map[string]any, key string) string {
	if meta == nil {
		return ""
	}
	v, _ := meta[key].(string)
	return strings.TrimSpace(v)
}

func metaBool(meta map[string]any, key string) bool {
	if meta == nil {
		return false
	}
	switch v := meta[key].(type) {
	case bool:
		return v
	case string:
		s := strings.TrimSpace(strings.ToLower(v))
		return s == "1" || s == "true" || s == "yes"
	default:
		return false
	}
}
