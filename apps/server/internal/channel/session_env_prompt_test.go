package channel

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPrependTextToPromptPayload(t *testing.T) {
	t.Parallel()
	payload, _ := json.Marshal(map[string]any{"type": "prompt", "text": "hello", "source": "web"})
	got := prependTextToPromptPayload(payload, "Session environment:\nTEST_ENV_HOST=1.2.3.4")
	var body map[string]any
	if err := json.Unmarshal(got, &body); err != nil {
		t.Fatal(err)
	}
	text, _ := body["text"].(string)
	if !strings.HasPrefix(text, "Session environment:") || !strings.Contains(text, "hello") {
		t.Fatalf("text=%q", text)
	}
	if body["source"] != "web" {
		t.Fatalf("source=%v", body["source"])
	}
	again := prependTextToPromptPayload(got, "Session environment:\nTEST_ENV_HOST=1.2.3.4")
	if string(again) != string(got) {
		t.Fatal("expected idempotent prepend")
	}
}
