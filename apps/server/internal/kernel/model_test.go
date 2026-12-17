package kernel

import "testing"

func TestIsRealtimeModelProtocol(t *testing.T) {
	for _, p := range []string{"realtime-sts", "openai-realtime", "xai-realtime", "realtime", "stt-tts"} {
		if !IsRealtimeModelProtocol(p) {
			t.Fatalf("%q should be realtime", p)
		}
	}
	for _, p := range []string{"openai", "anthropic", "cursor", "gemini", ""} {
		if IsRealtimeModelProtocol(p) {
			t.Fatalf("%q should not be realtime", p)
		}
	}
}

func TestModelBindingCheckAcceptsRealtime(t *testing.T) {
	b := modelBinding{
		Protocol: "realtime-sts",
		BaseURL:  "wss://v.example/v1/realtime",
		Model:    "qwen3-omni",
	}
	if err := b.check(); err != nil {
		t.Fatal(err)
	}
	b.Protocol = "gemini"
	if err := b.check(); err == nil {
		t.Fatal("gemini must fail")
	}
}
