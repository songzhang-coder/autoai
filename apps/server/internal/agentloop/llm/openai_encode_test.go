package llm

import "testing"

func TestResolveOpenAIEndpointModes(t *testing.T) {
	cases := []struct {
		base string
		want string
	}{
		{"", ""},
		{"https://api.example.com/v1/chat/completions", "chat_completions"},
		{"https://api.example.com/v1/responses", "responses"},
		{"https://api.example.com/v1", "chat_completions"},
	}
	for _, c := range cases {
		if _, mode := resolveOpenAIEndpoint(c.base); mode != c.want {
			t.Fatalf("resolveOpenAIEndpoint(%q) mode=%q want %q", c.base, mode, c.want)
		}
	}
}

func TestIsInlineThinkingModel(t *testing.T) {
	cases := map[string]bool{
		"glm-4.6":     true,
		"GLM-5.2":     true,
		"qwen3-coder": true,
		"qwq-32b":     true,
		"gpt-5":       false,
		"claude":      false,
		"":            false,
	}
	for model, want := range cases {
		if got := isInlineThinkingModel(model); got != want {
			t.Fatalf("isInlineThinkingModel(%q)=%v want %v", model, got, want)
		}
	}
}
