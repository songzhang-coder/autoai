package channel

import "testing"

func TestJobBeatCopiesCaller(t *testing.T) {
	if jobBeat(PromptJob{}) != "" {
		t.Fatal("spoken user turn has no beat")
	}
	if got := jobBeat(PromptJob{Beat: "wake"}); got != "wake" {
		t.Fatalf("wake beat=%q", got)
	}
	if got := jobBeat(PromptJob{Metadata: map[string]any{"beat": "intro"}}); got != "intro" {
		t.Fatalf("intro beat=%q", got)
	}
}

func TestStampBeatDelta(t *testing.T) {
	job := PromptJob{Beat: "intro"}
	user := map[string]any{
		"action":  "message_added",
		"message": map[string]any{"type": "user"},
	}
	got := stampBeatDelta(user, job)
	if got["scheduledTrigger"] != true || got["beat"] != "intro" || got["action"] != "message_added" {
		t.Fatalf("stamped=%v", got)
	}
	assistant := stampBeatDelta(map[string]any{
		"action":  "message_added",
		"message": map[string]any{"type": "assistant"},
	}, job)
	if _, ok := assistant["scheduledTrigger"]; ok {
		t.Fatal("assistant stays a work bubble")
	}
	plain := stampBeatDelta(map[string]any{
		"action":  "message_added",
		"message": map[string]any{"type": "user"},
	}, PromptJob{})
	if _, ok := plain["scheduledTrigger"]; ok {
		t.Fatal("spoken user turn stays a user bubble")
	}
}

func TestStampBeatOnItemCompleted(t *testing.T) {
	for _, beat := range []string{"dream", "resume", "wake", "intro"} {
		job := PromptJob{Beat: beat}
		item := map[string]any{
			"index":    1,
			"itemKind": "user",
			"message":  map[string]any{"type": "user"},
		}
		got := stampBeatOnEvent(TypeItemCompleted, item, job)
		if got["scheduledTrigger"] != true || got["beat"] != beat {
			t.Fatalf("item.completed %s=%v", beat, got)
		}
	}
	tool := stampBeatOnEvent(TypeItemCompleted, map[string]any{
		"itemKind": "tool_use",
		"message":  map[string]any{"type": "assistant"},
	}, PromptJob{Beat: "dream"})
	if _, ok := tool["beat"]; ok {
		t.Fatal("tool item stays without beat")
	}
	// Claude 协议：tool_result 外层 type 也是 user，绝不能盖成 Wake。
	toolResult := stampBeatOnEvent(TypeItemCompleted, map[string]any{
		"itemKind": "tool_result",
		"message": map[string]any{
			"type": "user",
			"message": map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{"type": "tool_result", "content": "ok"},
				},
			},
		},
	}, PromptJob{Beat: "wake"})
	if _, ok := toolResult["beat"]; ok {
		t.Fatal("tool_result stays without beat")
	}
	toolResultNoKind := stampBeatOnEvent(TypeItemCompleted, map[string]any{
		"message": map[string]any{
			"type": "user",
			"message": map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{"type": "tool_result", "content": "ok"},
				},
			},
		},
	}, PromptJob{Beat: "wake"})
	if _, ok := toolResultNoKind["beat"]; ok {
		t.Fatal("tool_result without itemKind stays without beat")
	}
	skipped := stampBeatOnEvent("turn.terminal", map[string]any{
		"itemKind": "user",
		"message":  map[string]any{"type": "user"},
	}, PromptJob{Beat: "resume"})
	if _, ok := skipped["beat"]; ok {
		t.Fatal("non-item events stay plain")
	}
}

func TestIngressFromPromptItemBeat(t *testing.T) {
	msg := ingressFromPromptItem("u", "scheduled", "s1", "巡检IM", map[string]any{"beat": "wake"})
	if msg.Beat != "wake" {
		t.Fatalf("ingress=%+v", msg)
	}
	intro := ingressFromPromptItem("u", "intro", "s1", "开工", map[string]any{"beat": "intro"})
	if intro.Beat != "intro" || intro.Plan.ChannelType != "intro" {
		t.Fatalf("intro=%+v", intro)
	}
	vis := ingressFromPromptItem("u", "web", "s1", "你好", map[string]any{})
	if vis.Beat != "" {
		t.Fatal("web prompt stays a user turn")
	}
}

func TestAcpUserPromptMessage(t *testing.T) {
	msg := acpUserPromptMessage("hello")
	if msg["isMeta"] == true {
		t.Fatal("beat message stays a visible user message")
	}
}
