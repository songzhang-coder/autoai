package voice

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestAskBotToolSchema(t *testing.T) {
	s := askBotToolSchema()
	if s["name"] != AskBotToolName {
		t.Fatalf("%v", s)
	}
	raw, _ := json.Marshal(s)
	if !json.Valid(raw) {
		t.Fatal(string(raw))
	}
}

func TestEmitToolCallDedupes(t *testing.T) {
	var calls []string
	up := &realtimeUpstream{
		cb: UpstreamCallbacks{
			OnToolCall: func(callID, name, arguments string) {
				calls = append(calls, callID+":"+name+":"+arguments)
			},
		},
		pendingArgs:  map[string]*toolCallDraft{},
		emittedCalls: map[string]struct{}{},
		openCalls:    map[string]toolCallDraftSnapshot{},
	}
	up.emitToolCall("c1", AskBotToolName, `{"request":"a"}`)
	up.emitToolCall("c1", AskBotToolName, `{"request":"a"}`)
	if len(calls) != 1 {
		t.Fatalf("%v", calls)
	}
	if _, ok := up.openCalls["c1"]; !ok {
		t.Fatal("openCalls missing")
	}
}

func TestOnFunctionArgsDone(t *testing.T) {
	var gotCall, gotName, gotArgs string
	up := &realtimeUpstream{
		cb: UpstreamCallbacks{
			OnToolCall: func(callID, name, arguments string) {
				gotCall, gotName, gotArgs = callID, name, arguments
			},
		},
		pendingArgs:  map[string]*toolCallDraft{},
		emittedCalls: map[string]struct{}{},
		openCalls:    map[string]toolCallDraftSnapshot{},
	}
	up.onFunctionArgsDone(map[string]any{
		"call_id":   "fc-1",
		"name":      AskBotToolName,
		"arguments": `{"request":"帮我查邮件"}`,
	})
	if gotCall != "fc-1" || gotName != AskBotToolName || gotArgs != `{"request":"帮我查邮件"}` {
		t.Fatalf("%s %s %s", gotCall, gotName, gotArgs)
	}
}

func TestBargeInMarksOpenCallsCancelled(t *testing.T) {
	up := &realtimeUpstream{
		openCalls:      map[string]toolCallDraftSnapshot{"call_1": {name: AskBotToolName, args: `{}`}},
		cancelledCalls: map[string]struct{}{},
	}
	// conn nil → writeJSON 失败，但 cancelled 标记仍要落上。
	up.BargeIn()
	if _, ok := up.cancelledCalls["call_1"]; !ok {
		t.Fatal("expected cancelled")
	}
}

func TestIsSoftUpstreamError(t *testing.T) {
	err := fmt.Errorf("function_call_output for call_id call_x belongs to a cancelled call and will not be applied")
	if !isSoftUpstreamError(err) {
		t.Fatal("expected soft")
	}
	if isSoftUpstreamError(fmt.Errorf("dial timeout")) {
		t.Fatal("timeout must stay hard")
	}
}

func TestOnResponseDoneCancelsOpenCalls(t *testing.T) {
	up := &realtimeUpstream{
		openCalls:      map[string]toolCallDraftSnapshot{"call_a": {name: AskBotToolName}},
		cancelledCalls: map[string]struct{}{},
	}
	up.onResponseDone(map[string]any{
		"response": map[string]any{
			"status": "cancelled",
			"output": []any{
				map[string]any{"type": "function_call", "call_id": "call_b"},
			},
		},
	})
	if _, ok := up.cancelledCalls["call_a"]; !ok {
		t.Fatal("open call should cancel")
	}
	if _, ok := up.cancelledCalls["call_b"]; !ok {
		t.Fatal("output call should cancel")
	}
}
