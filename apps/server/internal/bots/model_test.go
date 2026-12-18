package bots

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/testdb"
)

func TestFilterKnownProviderIDs(t *testing.T) {
	providers := []any{
		map[string]any{"id": "keep", "provider": "openai", "defaultModel": "m"},
	}
	got := filterKnownProviderIDs(providers, []string{"gone", "keep", "gone", "keep", ""})
	if len(got) != 1 || got[0] != "keep" {
		t.Fatalf("got=%v", got)
	}
}

func TestResolveModelProviderPatch(t *testing.T) {
	providers := []any{
		map[string]any{
			"id":           "deepseek",
			"provider":     "openai",
			"baseUrl":      "https://api.deepseek.com/",
			"defaultModel": "deepseek-chat",
			"apiKey":       "sk-1",
			"authToken":    "tok-1",
		},
	}
	got, err := resolveModelProviderPatch(providers, "deepseek")
	if err != nil {
		t.Fatal(err)
	}
	if got[kernel.KeyModelProviderID] != "deepseek" ||
		got[kernel.KeyModelProtocol] != "openai" ||
		got[kernel.KeyModelBaseURL] != "https://api.deepseek.com" ||
		got[kernel.KeyModel] != "deepseek-chat" ||
		got[kernel.KeyModelAPIKey] != "sk-1" ||
		got[kernel.KeyModelAuthToken] != "tok-1" ||
		got[kernel.KeyContextWindow] != strconv.Itoa(kernel.DefaultModelContextWindow) {
		t.Fatalf("patch=%v", got)
	}
	providers = []any{
		map[string]any{
			"id":            "big",
			"provider":      "openai",
			"baseUrl":       "https://big.example",
			"defaultModel":  "big-model",
			"contextWindow": 2_000_000,
			"apiKey":        "sk-2",
		},
	}
	got, err = resolveModelProviderPatch(providers, "big")
	if err != nil {
		t.Fatal(err)
	}
	if got[kernel.KeyContextWindow] != "2000000" {
		t.Fatalf("contextWindow=%q", got[kernel.KeyContextWindow])
	}
	cleared, err := resolveModelProviderPatch(providers, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range modelSessionKeys {
		if cleared[key] != "" {
			t.Fatalf("clear %s=%q", key, cleared[key])
		}
	}
	if _, err := resolveModelProviderPatch(providers, "missing"); !errors.Is(err, errUnknownModelProvider) {
		t.Fatalf("err=%v", err)
	}

	realtime := []any{
		map[string]any{
			"id":           "omni",
			"provider":     "realtime-sts",
			"baseUrl":      "wss://v.example/v1/realtime/",
			"defaultModel": "qwen3-omni",
			"apiKey":       "vk",
		},
	}
	got, err = resolveModelProviderPatch(realtime, "omni")
	if err != nil {
		t.Fatal(err)
	}
	if got[kernel.KeyModelProtocol] != "realtime-sts" ||
		got[kernel.KeyModelBaseURL] != "wss://v.example/v1/realtime" ||
		got[kernel.KeyModel] != "qwen3-omni" ||
		got[kernel.KeyModelAPIKey] != "vk" {
		t.Fatalf("realtime patch=%v", got)
	}
}

func TestWriteBotModelProviders(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &attachStub{store: s}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "model-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if err := s.PatchUserEnv(ctx, user, map[string]any{
		userKeyLLMProviders: []any{
			map[string]any{
				"id":           "main",
				"provider":     "openai",
				"baseUrl":      "https://main.example",
				"defaultModel": "main-model",
				"apiKey":       "main-key",
			},
			map[string]any{
				"id":            "sub",
				"provider":      "anthropic",
				"baseUrl":       "https://sub.example",
				"defaultModel":  "sub-model",
				"contextWindow": 2_000_000,
				"apiKey":        "sub-key",
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	b, err := m.createBot(ctx, user, "Lead", "盯盘", "", "main", []string{"sub", "main"}, "rt-model00000000001", "Model")
	if err != nil {
		t.Fatal(err)
	}
	env, err := s.GetSessionOverrideEnv(ctx, user, b.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if env[kernel.KeyModelProviderID] != "main" || env[kernel.KeyModel] != "main-model" {
		t.Fatalf("main model env=%v", env)
	}
	if env[kernel.KeySubtaskModelProviderID] != `["sub","main"]` {
		t.Fatalf("subtask=%q", env[kernel.KeySubtaskModelProviderID])
	}
	if env[kernel.KeySubtaskModelProviderRR] != "0" {
		t.Fatalf("rr=%q", env[kernel.KeySubtaskModelProviderRR])
	}
	body := m.botJSON(ctx, b)
	ids, _ := body["subtaskModelProviderIds"].([]string)
	if body["modelProviderId"] != "main" || len(ids) != 2 || ids[0] != "sub" || ids[1] != "main" {
		t.Fatalf("json=%v", body)
	}
	child, rrPatch := kernel.LongTaskEnvFromBot(env, b.ID)
	if child[kernel.KeyModelProviderID] != "sub" {
		t.Fatalf("child provider=%q", child[kernel.KeyModelProviderID])
	}
	if child[kernel.KeyModel] != "" || child[kernel.KeyModelAPIKey] != "" {
		t.Fatalf("child should clear resolved keys: %v", child)
	}
	if _, ok := child[kernel.KeySubtaskModelProviderID]; ok {
		t.Fatalf("subtask key leaked: %v", child)
	}
	if rrPatch[kernel.KeySubtaskModelProviderRR] != "1" {
		t.Fatalf("rr=%v", rrPatch)
	}
}

func TestModelPatchFromDBProvider(t *testing.T) {
	p := store.LLMProvider{
		ID: "prov-1", Name: "OpenAI", Protocol: "openai",
		BaseURL: "https://api.example/v1/", Model: "gpt-x", APIKey: "sk-db", AuthToken: "tok-db",
	}
	got := modelPatchFromDBProvider(p)
	if got[kernel.KeyModelProviderID] != "prov-1" ||
		got[kernel.KeyModelProtocol] != "openai" ||
		got[kernel.KeyModelBaseURL] != "https://api.example/v1" ||
		got[kernel.KeyModel] != "gpt-x" ||
		got[kernel.KeyModelAPIKey] != "sk-db" ||
		got[kernel.KeyModelAuthToken] != "tok-db" ||
		got[kernel.KeyContextWindow] != strconv.Itoa(kernel.DefaultModelContextWindow) {
		t.Fatalf("patch=%v", got)
	}
}
