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
