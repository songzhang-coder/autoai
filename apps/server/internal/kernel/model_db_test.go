package kernel

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/testdb"
)

func TestDefaultBindingPrefersDBAndHotReloads(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	id := fmt.Sprintf("test-llm-%d", time.Now().UnixNano())
	p := store.LLMProvider{
		ID: id, Name: "db default", Protocol: "openai",
		BaseURL: "https://db.example/v1", Model: "db-model-1", APIKey: "db-key", IsDefault: true,
	}
	if err := st.CreateLLMProvider(ctx, p); err != nil {
		t.Fatalf("create provider: %v", err)
	}
	defer func() { _ = st.DeleteLLMProvider(ctx, id) }()
	if err := st.SetDefaultLLMProvider(ctx, id); err != nil {
		t.Fatalf("set default: %v", err)
	}

	env := config.Model{Protocol: "anthropic", BaseURL: "https://env.example/v1", Model: "env-model", APIKey: "env-key"}
	k := New(st, nil, testTerminals, env)
	b, err := k.defaultBinding()
	if err != nil {
		t.Fatalf("default binding with db provider: %v", err)
	}
	if b.Protocol != "openai" || b.Model != "db-model-1" || b.APIKey != "db-key" {
		t.Fatalf("db default should win over env: %+v", b)
	}
	if err := k.CheckDefaultModel(); err != nil {
		t.Fatalf("check default model with db provider: %v", err)
	}

	// Update the DB row and re-resolve without rebuilding the kernel (hot effect).
	p.Model = "db-model-2"
	if err := st.UpdateLLMProvider(ctx, p); err != nil {
		t.Fatalf("update provider: %v", err)
	}
	b, err = k.defaultBinding()
	if err != nil || b.Model != "db-model-2" {
		t.Fatalf("db default should reload without restart: binding=%+v err=%v", b, err)
	}

	// Deleting the DB default falls back to the environment default.
	if err := st.DeleteLLMProvider(ctx, id); err != nil {
		t.Fatalf("delete provider: %v", err)
	}
	b, err = k.defaultBinding()
	if err != nil || b.Protocol != "anthropic" || b.Model != "env-model" {
		t.Fatalf("env fallback after deleting db default: binding=%+v err=%v", b, err)
	}
}

func TestCheckDefaultModelAllowsDBDefaultWithoutEnv(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	id := fmt.Sprintf("test-llm-nokey-%d", time.Now().UnixNano())
	p := store.LLMProvider{
		ID: id, Name: "db only", Protocol: "openai",
		BaseURL: "https://db.example/v1", Model: "db-model", APIKey: "db-key", IsDefault: true,
	}
	if err := st.CreateLLMProvider(ctx, p); err != nil {
		t.Fatalf("create provider: %v", err)
	}
	defer func() { _ = st.DeleteLLMProvider(ctx, id) }()
	if err := st.SetDefaultLLMProvider(ctx, id); err != nil {
		t.Fatalf("set default: %v", err)
	}
	k := New(st, nil, testTerminals, config.Model{})
	if err := k.CheckDefaultModel(); err != nil {
		t.Fatalf("db-only default should be accepted: %v", err)
	}
	if _, err := k.defaultBinding(); err != nil {
		t.Fatalf("db-only default binding: %v", err)
	}

	// A default DB provider without credentials is rejected with a settings-page hint.
	p.APIKey = ""
	p.AuthToken = ""
	if err := st.UpdateLLMProvider(ctx, p); err != nil {
		t.Fatalf("clear provider credentials: %v", err)
	}
	_, err := k.defaultBinding()
	if err == nil || !strings.Contains(err.Error(), "设置页") {
		t.Fatalf("missing settings-page hint for credentialless default: %v", err)
	}
}
