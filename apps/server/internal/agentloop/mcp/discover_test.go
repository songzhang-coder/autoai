package mcp

import "testing"

func TestServerConfigFromMapReadsRemoteFields(t *testing.T) {
	cfg := ServerConfigFromMap("demo", map[string]any{
		"type":             "http",
		"url":              "https://example.test/mcp",
		"http_headers":     map[string]any{"X-A": "a"},
		"env_http_headers": map[string]any{"X-B": "B_ENV"},
	})
	if cfg.Name != "demo" || cfg.Type != "http" || cfg.URL != "https://example.test/mcp" || cfg.Headers["X-A"] != "a" || cfg.EnvHeaders["X-B"] != "B_ENV" {
		t.Fatalf("%+v", cfg)
	}
}
