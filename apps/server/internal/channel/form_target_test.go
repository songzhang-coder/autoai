package channel

import "testing"

func TestFormDeliveryStaysOnAssistant(t *testing.T) {
	t.Parallel()
	if got := formReplySession("assistant", "assistant", false, map[string]any{"kind": "form"}); got != "assistant" {
		t.Fatalf("assistant form=%s", got)
	}
	if got := formEventSession("assistant", "worker", "decide.add", false); got != "assistant" {
		t.Fatalf("assistant decide.add=%s", got)
	}
}

func TestFormDeliveryFromLongTaskUsesAssistant(t *testing.T) {
	t.Parallel()
	if got := formReplySession("worker", "assistant", true, map[string]any{"kind": "form"}); got != "assistant" {
		t.Fatalf("worker form=%s", got)
	}
	if got := formReplySession("worker", "assistant", true, map[string]any{"kind": "text"}); got != "worker" {
		t.Fatalf("worker text=%s", got)
	}
	if got := formEventSession("worker", "assistant", "decide.add", true); got != "assistant" {
		t.Fatalf("worker decide.add=%s", got)
	}
	if got := formEventSession("worker", "assistant", "decide.done", true); got != "worker" {
		t.Fatalf("worker decide.done=%s", got)
	}
}
