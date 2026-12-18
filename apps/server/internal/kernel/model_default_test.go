package kernel

import (
	"strings"
	"testing"

	"autoai/agent/internal/common/config"
)

func TestDefaultBindingWithoutModelExplainsSetup(t *testing.T) {
	_, err := New(nil, nil, testTerminals, config.Model{}).defaultBinding()
	if err == nil {
		t.Fatal("empty default model must fail")
	}
	if !strings.Contains(err.Error(), "未配置模型") || !strings.Contains(err.Error(), "LLM_PROVIDER") {
		t.Fatalf("message should say no model is configured and name LLM_PROVIDER: %v", err)
	}
	_, err = New(nil, nil, testTerminals, config.Model{Protocol: "openai", Model: "m"}).defaultBinding()
	if err == nil || !strings.Contains(err.Error(), "未配置 Base URL") {
		t.Fatalf("incomplete default model keeps its own reason: %v", err)
	}
}

func TestDefaultBindingRequiresCredentialBeforeUpstreamRequest(t *testing.T) {
	incomplete := config.Model{Protocol: "openai", BaseURL: "https://api.example/v1", Model: "m-1"}
	_, err := New(nil, nil, testTerminals, incomplete).defaultBinding()
	if err == nil || !strings.Contains(err.Error(), "未配置 API Key") ||
		!strings.Contains(err.Error(), "LLM_API_KEY") || !strings.Contains(err.Error(), "LLM_AUTH_TOKEN") {
		t.Fatalf("missing credential must fail with a clear message: %v", err)
	}
	if err := New(nil, nil, testTerminals, incomplete).CheckDefaultModel(); err == nil || !strings.Contains(err.Error(), "LLM_API_KEY") {
		t.Fatalf("CheckDefaultModel must reject a default model without credential: %v", err)
	}

	withKey := incomplete
	withKey.APIKey = "sk-test"
	if _, err := New(nil, nil, testTerminals, withKey).defaultBinding(); err != nil {
		t.Fatalf("default model with API key must pass: %v", err)
	}
	withToken := incomplete
	withToken.AuthToken = "tok-test"
	if _, err := New(nil, nil, testTerminals, withToken).defaultBinding(); err != nil {
		t.Fatalf("default model with auth token must pass: %v", err)
	}
	cursor := config.Model{Protocol: "cursor", Model: "m-1"}
	if _, err := New(nil, nil, testTerminals, cursor).defaultBinding(); err != nil {
		t.Fatalf("cursor default model uses its own CLI login and needs no API key: %v", err)
	}
}
