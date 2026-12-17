package botruntime

import "testing"

func TestResolveAppendKind(t *testing.T) {
	cases := []struct {
		protocol, base, want string
	}{
		{"realtime-sts", "wss://example/v1/realtime", AppendRealtime},
		{"openai-realtime", "wss://x", AppendRealtime},
		{"xai-realtime", "wss://x", AppendRealtime},
		{"realtime", "wss://x", AppendRealtime},
		{"openai", "https://api.openai.com/v1/responses", AppendNone},
		{"openai", "https://api.openai.com/v1", AppendNone},
		{"openai", "https://api.deepseek.com", AppendNone},
		{"openai", "https://api.deepseek.com/v1/responses", AppendNone},
		{"openai", "https://api.example.com/v1/responses", AppendNone},
		{"openai", "https://gw/v1/chat/completions", AppendNone},
		{"anthropic", "https://api.anthropic.com", AppendNone},
		{"cursor", "", AppendNone},
	}
	for _, tc := range cases {
		got := ResolveAppendKind(tc.protocol, tc.base)
		if got != tc.want {
			t.Fatalf("protocol=%q base=%q got=%q want=%q", tc.protocol, tc.base, got, tc.want)
		}
	}
}
