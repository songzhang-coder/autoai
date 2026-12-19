package agentloop

import (
	"testing"

	"autoai/agent/internal/agentloop/mcp"
	"autoai/agent/internal/kernel"
)

func TestSessionEnvAndUsageHelpers(t *testing.T) {
	in := map[string]string{"A": "1"}
	out := cloneEnv(in)
	out["A"] = "2"
	if in["A"] != "1" {
		t.Fatalf("cloneEnv should copy map, got %#v", in)
	}
	if got := cloneEnv(nil); got == nil || len(got) != 0 {
		t.Fatalf("cloneEnv(nil) = %#v", got)
	}
	empty := emptySessionUsage()
	if empty["totalTokens"] != 0 || empty["inputTokens"] != 0 || empty["apiDurationMs"] != 0 {
		t.Fatalf("unexpected empty usage: %#v", empty)
	}
	normalized := normalizeSessionUsageMap(map[string]any{
		"inputTokens":     10,
		"outputTokens":    float64(5),
		"cacheReadTokens": 2,
	})
	if normalized["inputTokens"] != 10 || normalized["outputTokens"] != 5 || normalized["cacheReadTokens"] != 2 {
		t.Fatalf("unexpected normalized usage: %#v", normalized)
	}
	if normalized["totalTokens"] != 17 {
		t.Fatalf("total should sum fields, got %#v", normalized["totalTokens"])
	}
	if got := cloneUsage(map[string]any{"totalTokens": 9}); got["totalTokens"] != 9 || got["inputTokens"] != 0 {
		t.Fatalf("cloneUsage = %#v", got)
	}
	if got := normalizeSessionUsageMap(nil); len(got) != 8 {
		t.Fatalf("nil usage should return full field set, got %#v", got)
	}
}

func TestFilterSchedulerBotMCPAndLLMConfig(t *testing.T) {
	list := []mcp.ServerConfig{
		{Name: "autoai-session"},
		{Name: " session "},
		{Name: "autoai-host"},
		{Name: "autoai-memory"},
		{Name: ""},
	}
	got := filterSchedulerBotMCP(list)
	if len(got) != 2 || got[0].Name != "autoai-session" || got[1].Name != " session " {
		t.Fatalf("unexpected filtered MCP list: %#v", got)
	}
	if got := filterSchedulerBotMCP(nil); got == nil || len(got) != 0 {
		t.Fatalf("nil filter should return empty slice, got %#v", got)
	}
	cfg := llmConfig(kernel.RuntimeModel{Protocol: "openai", BaseURL: "http://x/v1", APIKey: "k", AuthToken: "t", Name: "m"})
	if cfg.Protocol != "openai" || cfg.BaseURL != "http://x/v1" || cfg.APIKey != "k" || cfg.AuthToken != "t" || cfg.Model != "m" {
		t.Fatalf("unexpected llm config: %#v", cfg)
	}
}
