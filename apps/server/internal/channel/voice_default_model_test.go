package channel

import (
	"testing"

	"autoai/agent/internal/common/config"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/voice"
)

func TestWithDefaultModelForVoice(t *testing.T) {
	def := config.Model{Protocol: "realtime-sts", BaseURL: "wss://voice.example/v1/realtime", Model: "voice", APIKey: "k"}

	// 会话没有选择模型服务商：语音与普通回合一样用网关默认模型。
	stored := map[string]string{"CWD": "bot-x"}
	got := withDefaultModel(stored, def)
	if _, err := voice.ConfigFromEnv(got); err != nil {
		t.Fatalf("default realtime model should be usable for voice: %v", err)
	}
	if got["CWD"] != "bot-x" || got[kernel.KeyModelAPIKey] != "k" {
		t.Fatalf("unexpected env: %v", got)
	}
	if _, ok := stored[kernel.KeyModelProtocol]; ok {
		t.Fatal("input env must not be modified")
	}

	// 会话自己选了模型：不覆盖。
	chosen := map[string]string{kernel.KeyModelProtocol: "openai", kernel.KeyModelBaseURL: "https://api.example"}
	if got := withDefaultModel(chosen, def); got[kernel.KeyModelProtocol] != "openai" {
		t.Fatalf("session model must win: %v", got)
	}

	// 网关没有默认模型：保持原样。
	if got := withDefaultModel(stored, config.Model{}); got[kernel.KeyModelProtocol] != "" {
		t.Fatalf("no default model: %v", got)
	}

	// 默认模型只有 LLM_AUTH_TOKEN 时也带上凭据。
	if got := withDefaultModel(stored, config.Model{Protocol: "realtime-sts", AuthToken: "t"}); got[kernel.KeyModelAPIKey] != "t" {
		t.Fatalf("auth token fallback: %v", got)
	}
}
