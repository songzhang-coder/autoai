package botruntime

import (
	"strings"
	"testing"
)

func TestRealtimePayloadErrorNested(t *testing.T) {
	err := realtimePayloadError(map[string]any{
		"type": "error",
		"error": map[string]any{
			"code":    "resource_exhausted",
			"message": "duplex_session_capacity_exhausted: limit=1",
		},
	})
	if err == nil || !strings.Contains(err.Error(), "duplex_session_capacity_exhausted") {
		t.Fatalf("err=%v", err)
	}
}

func TestTextFromContent(t *testing.T) {
	got := textFromContent([]any{
		map[string]any{"type": "output_text", "text": "hello"},
		map[string]any{"type": "text", "text": " world"},
	})
	if got != "helloworld" {
		t.Fatalf("got=%q", got)
	}
}

func TestClipRealtimeText(t *testing.T) {
	if got := clipRealtimeText("short"); got != "short" {
		t.Fatalf("got=%q", got)
	}
	long := strings.Repeat("a", 9000)
	got := clipRealtimeText(long)
	if len(got) >= len(long) || !strings.Contains(got, "\n…\n") {
		t.Fatalf("clipped=%d", len(got))
	}
}

func TestIsDuplexWrapperResponse(t *testing.T) {
	if !isDuplexWrapperResponse(map[string]any{"id": "resp-duplex-abc-0-1"}) {
		t.Fatal("want duplex wrapper id")
	}
	if isDuplexWrapperResponse(map[string]any{"id": "resp_36b9d20f68de4254bd71ddf5310845ab"}) {
		t.Fatal("inner model response is not the duplex wrapper")
	}
	if !isDuplexWrapperResponse(map[string]any{
		"id": "resp_x",
		"metadata": map[string]any{
			"end_of_turn": true,
		},
	}) {
		t.Fatal("end_of_turn marks duplex completion")
	}
}

func TestIsRealtimeSessionDead(t *testing.T) {
	cases := []struct {
		msg  string
		want bool
	}{
		{"write tcp: broken pipe", true},
		{"Response is not active: resp-duplex-x", true},
		{"response.cancel requires an active response", true},
		{"function_call_output already exists for call_id call_x", true},
		{"response.create cannot reserve options while another response is active.", true},
		{"realtime empty response", true},
		{"session.update cannot change instructions after the native duplex context is initialized", true},
		{"read tcp 203.0.113.79:44236->203.0.113.46:8091: i/o timeout", true},
		{"context deadline exceeded", true},
		{"upstream 500", false},
		{"", false},
	}
	for _, c := range cases {
		err := error(nil)
		if c.msg != "" {
			err = errString(c.msg)
		}
		if got := IsRealtimeSessionDead(err); got != c.want {
			t.Fatalf("%q: got %v want %v", c.msg, got, c.want)
		}
	}
}

type errString string

func (e errString) Error() string { return string(e) }
