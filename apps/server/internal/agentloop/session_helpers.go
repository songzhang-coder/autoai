package agentloop

import (
	"strings"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/agentloop/mcp"
	"autoai/agent/internal/kernel"
)

func cloneEnv(in map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		out[k] = v
	}
	return out
}

// emptySessionUsage 与前端 / sessionsvc 的 camelCase sessionUsage 口径对齐。
func emptySessionUsage() map[string]any {
	return map[string]any{
		"totalTokens":         0,
		"inputTokens":         0,
		"outputTokens":        0,
		"cacheReadTokens":     0,
		"cacheCreationTokens": 0,
		"activeDurationMs":    0,
		"apiDurationMs":       0,
		"toolDurationMs":      0,
	}
}

// cloneUsage 复制并规范化为前端可解析的 camelCase 全字段快照。
func cloneUsage(in map[string]any) map[string]any {
	return normalizeSessionUsageMap(in)
}

// normalizeSessionUsageMap 把用量种子规范为完整的 camelCase 字段集。
func normalizeSessionUsageMap(in map[string]any) map[string]any {
	out := emptySessionUsage()
	if in == nil {
		return out
	}
	inTok := intFromUsage(in["inputTokens"])
	outTok := intFromUsage(in["outputTokens"])
	cacheRead := intFromUsage(in["cacheReadTokens"])
	cacheCreation := intFromUsage(in["cacheCreationTokens"])
	active := intFromUsage(in["activeDurationMs"])
	api := intFromUsage(in["apiDurationMs"])
	tool := intFromUsage(in["toolDurationMs"])
	total := intFromUsage(in["totalTokens"])
	if total <= 0 {
		total = inTok + outTok + cacheRead + cacheCreation
	}
	out["inputTokens"] = inTok
	out["outputTokens"] = outTok
	out["cacheReadTokens"] = cacheRead
	out["cacheCreationTokens"] = cacheCreation
	out["activeDurationMs"] = active
	out["apiDurationMs"] = api
	out["toolDurationMs"] = tool
	out["totalTokens"] = total
	return out
}

// filterSchedulerBotMCP 本尊只接 session MCP（host 另走平台必接）。
func filterSchedulerBotMCP(list []mcp.ServerConfig) []mcp.ServerConfig {
	out := make([]mcp.ServerConfig, 0, len(list))
	for _, c := range list {
		name := strings.TrimSpace(strings.ToLower(c.Name))
		name = strings.TrimPrefix(name, "autoai-")
		if name == "session" {
			out = append(out, c)
		}
	}
	return out
}

func llmConfig(m kernel.RuntimeModel) llm.Config {
	return llm.Config{Protocol: m.Protocol, BaseURL: m.BaseURL, APIKey: m.APIKey, AuthToken: m.AuthToken, Model: m.Name}
}
