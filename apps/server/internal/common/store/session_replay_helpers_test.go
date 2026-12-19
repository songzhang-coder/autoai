package store

import (
	"encoding/json"
	"testing"

	"autoai/agent/internal/common/wsx"
)

func TestSessionReplayScalarHelpers(t *testing.T) {
	if !boolFromAny(true) || boolFromAny("true") || boolFromAny(nil) {
		t.Fatalf("unexpected boolFromAny results")
	}
	if got := stringFromAny("  hi  "); got != "hi" {
		t.Fatalf("stringFromAny trim = %q", got)
	}
	if got := stringFromAny(42); got != "" {
		t.Fatalf("stringFromAny non-string = %q", got)
	}
	cases := []struct {
		value any
		want  int
		ok    bool
	}{
		{float64(7), 7, true},
		{int(8), 8, true},
		{int64(9), 9, true},
		{json.Number("10"), 10, true},
		{json.Number("bad"), 0, false},
		{"11", 0, false},
		{nil, 0, false},
	}
	for _, tc := range cases {
		got, ok := intFromJSONNumber(tc.value)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("intFromJSONNumber(%#v) = (%d,%v), want (%d,%v)", tc.value, got, ok, tc.want, tc.ok)
		}
	}
}

func TestDecodeSessionEnvelopesRoundTrip(t *testing.T) {
	env := wsx.Envelope{ProtocolVersion: 4, EventID: "e1", SessionID: "s1", Type: "item.completed", Kind: "delta"}
	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeSessionEnvelopes([]SessionEventRecord{{PayloadJSON: string(raw)}})
	if err != nil || len(got) != 1 || got[0].EventID != "e1" || got[0].SessionID != "s1" {
		t.Fatalf("unexpected decode result: %#v err=%v", got, err)
	}
	if _, err := DecodeSessionEnvelopes([]SessionEventRecord{{PayloadJSON: "{bad"}}); err == nil {
		t.Fatalf("invalid payload should return error")
	}
	empty, err := DecodeSessionEnvelopes(nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("nil records should decode to empty, got %#v err=%v", empty, err)
	}
}

func TestReplayStageAndRunHelpers(t *testing.T) {
	if got := itemKindToStage("tool_use"); got != "tool_call" {
		t.Fatalf("tool_use stage = %q", got)
	}
	if got := itemKindToStage(" tool_result "); got != "tool_result" {
		t.Fatalf("tool_result stage = %q", got)
	}
	if got := itemKindToStage("anything"); got != "normal" {
		t.Fatalf("default stage = %q", got)
	}
	if got := deltaRunID(wsx.Envelope{RunID: "  worker-1 "}); got != "worker-1" {
		t.Fatalf("deltaRunID explicit = %q", got)
	}
	if got := deltaRunID(wsx.Envelope{}); got != "main" {
		t.Fatalf("deltaRunID fallback = %q", got)
	}
}
