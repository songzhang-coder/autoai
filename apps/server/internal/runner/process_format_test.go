package runner

import (
	"encoding/json"
	"testing"
)

func TestRunnerJSONIDHelpers(t *testing.T) {
	if got := jsonIDString("abc"); got != "abc" {
		t.Fatalf("string id = %q", got)
	}
	if got := jsonIDString(float64(0)); got != "0" {
		t.Fatalf("zero numeric id = %q", got)
	}
	if got := jsonIDString(float64(1700000000000000000)); got == "" {
		t.Fatalf("numeric id should map to uuid-like string")
	}
	if got := jsonIDString(true); got != "" {
		t.Fatalf("bool id should be empty, got %q", got)
	}
	if !sameJSONID("x", "x") || sameJSONID("x", "y") {
		t.Fatalf("sameJSONID string comparison failed")
	}
	if !sameJSONID(0, 0.0) || jsonIDString(0) != "0" {
		t.Fatalf("numeric zero ids should match")
	}
	if sameJSONID(nil, "x") {
		t.Fatalf("nil should not match string")
	}
	if got := uuidOrNumber(0); got != "0" {
		t.Fatalf("uuidOrNumber(0) = %q", got)
	}
	first := uuidOrNumber(1234567890)
	if first == "" || first != uuidOrNumber(1234567890) {
		t.Fatalf("uuidOrNumber should be deterministic, got %q", first)
	}
}

func TestPermissionRequestHelpers(t *testing.T) {
	params := map[string]any{
		"_meta": map[string]any{"autoai": map[string]any{"requestId": " req-meta "}},
	}
	if got := permissionBusinessRequestID(params); got != "req-meta" {
		t.Fatalf("meta requestId = %q", got)
	}
	if got := permissionBusinessRequestID(map[string]any{"requestId": " req-top "}); got != "req-top" {
		t.Fatalf("top requestId = %q", got)
	}
	if got := permissionBusinessRequestID(map[string]any{}); got != "" {
		t.Fatalf("missing requestId should be empty, got %q", got)
	}

	options := map[string]any{"options": []any{
		map[string]any{"optionId": "once", "kind": "allow_once"},
		map[string]any{"optionId": "always", "kind": "allow_always"},
	}}
	if got := pickPermissionAllowOptionID(options); got != "always" {
		t.Fatalf("allow_always should win, got %q", got)
	}
	onceOnly := map[string]any{"options": []any{
		map[string]any{"optionId": "o1", "kind": "allow-once"},
		map[string]any{"optionId": "o2", "kind": "allow"},
		map[string]any{"optionId": " ", "kind": "allow_always"},
	}}
	if got := pickPermissionAllowOptionID(onceOnly); got != "o1" {
		t.Fatalf("first allow_once should win, got %q", got)
	}
	if got := pickPermissionAllowOptionID(map[string]any{}); got != "allow-once" {
		t.Fatalf("fallback should be allow-once, got %q", got)
	}
}

func TestPromptPayloadHelpers(t *testing.T) {
	raw := json.RawMessage(`{"prompt":[{"type":"text","text":"hi"}],"pendingPromptId":" p-1 ","scheduledTrigger":true,"source":"web"}`)
	if got := extractPromptText(json.RawMessage(`{"text":"hello"}`)); got != "hello" {
		t.Fatalf("extractPromptText string = %q", got)
	}
	if got := extractPromptText(json.RawMessage(`not-json`)); got != "not-json" {
		t.Fatalf("extractPromptText raw = %q", got)
	}
	blocks := extractPromptBlocks(raw)
	if len(blocks) != 1 || blocks[0]["text"] != "hi" {
		t.Fatalf("unexpected prompt blocks: %#v", blocks)
	}
	pb := promptBlocksFromPayload(raw)
	if len(pb) != 1 || pb[0]["text"] != "hi" {
		t.Fatalf("unexpected PromptBlock conversion: %#v", pb)
	}
	fallback := extractPromptBlocks(json.RawMessage(`{"text":"fallback"}`))
	if len(fallback) != 1 || fallback[0]["text"] != "fallback" {
		t.Fatalf("unexpected fallback blocks: %#v", fallback)
	}
	rawFallback := extractPromptBlocks(json.RawMessage(`plain`))
	if len(rawFallback) != 1 || rawFallback[0]["text"] != "plain" {
		t.Fatalf("unexpected raw fallback blocks: %#v", rawFallback)
	}

	if got, ok := normalizePromptBlocks([]any{map[string]any{"type": "text"}}); !ok || len(got) != 1 {
		t.Fatalf("normalizePromptBlocks valid: %#v ok=%v", got, ok)
	}
	if _, ok := normalizePromptBlocks([]any{"bad"}); ok {
		t.Fatalf("normalizePromptBlocks should reject non-object rows")
	}
	if _, ok := normalizePromptBlocks("bad"); ok {
		t.Fatalf("normalizePromptBlocks should reject non-array")
	}

	meta := extractPromptMeta(raw)
	if meta["scheduledTrigger"] != true || meta["pendingPromptId"] != "p-1" {
		t.Fatalf("unexpected prompt meta: %#v", meta)
	}
	if got := extractPromptMeta(json.RawMessage(`{"pendingPromptId":"  ","scheduledTrigger":false}`)); got != nil {
		t.Fatalf("empty meta should be nil, got %#v", got)
	}
	if got := extractPromptMeta(json.RawMessage(`bad`)); got != nil {
		t.Fatalf("invalid meta json should be nil, got %#v", got)
	}
	tm := turnMetaFromPayload(raw)
	if !tm.ScheduledTrigger || tm.PendingPromptID != "p-1" || tm.Source != "" {
		t.Fatalf("unexpected TurnMeta: %#v", tm)
	}
	if !boolValue(true) || boolValue("true") {
		t.Fatalf("boolValue mismatch")
	}
	if got := stringValue("  x "); got != "x" {
		t.Fatalf("stringValue trim = %q", got)
	}
}
