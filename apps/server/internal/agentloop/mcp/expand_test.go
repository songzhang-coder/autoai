package mcp

import "testing"

func TestExpandConfigPlaceholders(t *testing.T) {
	cfg := ServerConfig{
		Name: "inbox",
		URL:  "${PLUGIN_BASE_URL}/mcp",
		Env: map[string]string{
			"PLUGIN_BASE_URL": "${PLUGIN_ORIGIN:-https://example.invalid}",
		},
		Headers:    map[string]string{"Authorization": "Bearer ${PLUGIN_AUTH_TOKEN}"},
		EnvHeaders: map[string]string{"X-Agent": "WS_AGENT_NAME"},
	}
	got := ExpandConfig(cfg, map[string]string{
		"PLUGIN_AUTH_TOKEN": "tok",
		"WS_AGENT_NAME":     "demo",
	})
	if got.URL != "https://example.invalid/mcp" {
		t.Fatalf("url=%q", got.URL)
	}
	if got.Headers["Authorization"] != "Bearer tok" || got.Headers["X-Agent"] != "demo" {
		t.Fatalf("headers=%v", got.Headers)
	}
	if got.EnvHeaders != nil {
		t.Fatalf("env headers must be folded into headers: %v", got.EnvHeaders)
	}
}
