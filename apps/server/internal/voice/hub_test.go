package voice

import "testing"

func TestConfigFromEnv(t *testing.T) {
	_, err := ConfigFromEnv(map[string]string{})
	if err == nil {
		t.Fatal("expected error without realtime protocol")
	}
	_, err = ConfigFromEnv(map[string]string{
		"LLM_PROVIDER": "openai",
		"LLM_BASE_URL": "https://api.example",
	})
	if err == nil {
		t.Fatal("expected error for non-realtime protocol")
	}
	cfg, err := ConfigFromEnv(map[string]string{
		"LLM_PROVIDER":    "realtime-sts",
		"LLM_BASE_URL":    "wss://gpu.example/v1/realtime",
		"LLM_MODEL":       "grok-voice",
		"LLM_PROVIDER_ID": "p1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Protocol != "realtime-sts" || cfg.BaseURL != "wss://gpu.example/v1/realtime" {
		t.Fatalf("%+v", cfg)
	}
	if cfg.InputCodec != "pcm16@16k" || cfg.ProviderID != "p1" || cfg.Model != "grok-voice" {
		t.Fatalf("%+v", cfg)
	}
}

func TestCodecFormat(t *testing.T) {
	if codecFormat("pcm16@24k") != "pcm16" {
		t.Fatal(codecFormat("pcm16@24k"))
	}
	if codecFormat("pcmu@8k") != "g711_ulaw" {
		t.Fatal(codecFormat("pcmu@8k"))
	}
}
