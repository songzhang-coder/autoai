package agentloop

import (
	"testing"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/kernel"
)

func TestMergeContextUsageScalesCategories(t *testing.T) {
	cats := []ContextCategory{
		{ID: "baseline", Name: "System prompt", Tokens: 1000, Color: "rgb(1,1,1)"},
		{ID: "conversation", Name: "Conversation", Tokens: 1000, Color: conversationColor},
	}
	usage := MergeContextUsage(4000, 100_000, cats)
	got, _ := usage["categories"].([]any)
	if len(got) != 2 {
		t.Fatalf("categories=%d", len(got))
	}
	baseline, _ := got[0].(map[string]any)
	conv, _ := got[1].(map[string]any)
	if baseline["tokens"] != 2000 || conv["tokens"] != 2000 {
		t.Fatalf("scaled baseline=%v conv=%v", baseline["tokens"], conv["tokens"])
	}
	if usage["totalTokens"] != 4000 {
		t.Fatalf("total=%v", usage["totalTokens"])
	}
}

func TestMergeContextUsageResidualWithoutConversation(t *testing.T) {
	cats := []ContextCategory{
		{ID: "baseline", Name: "System prompt", Tokens: 1000, Color: "rgb(1,1,1)"},
		{ID: "tools", Name: "Tool definitions", Tokens: 500, Color: "rgb(2,2,2)"},
	}
	usage := MergeContextUsage(8000, 150_000, cats)
	got, _ := usage["categories"].([]any)
	if len(got) != 3 {
		t.Fatalf("categories=%d want 3", len(got))
	}
	baseline, _ := got[0].(map[string]any)
	conv, _ := got[2].(map[string]any)
	if baseline["tokens"] != 1000 {
		t.Fatalf("baseline should stay 1000, got %v", baseline["tokens"])
	}
	if conv["id"] != "conversation" || conv["tokens"] != 6500 {
		t.Fatalf("conversation=%v", conv)
	}
}

func TestContextUsageConversationOnly(t *testing.T) {
	if !ContextUsageConversationOnly(map[string]any{
		"categories": []any{map[string]any{"name": "Conversation", "tokens": 10, "color": "x"}},
	}) {
		t.Fatal("expected conversation-only")
	}
	if ContextUsageConversationOnly(map[string]any{
		"categories": []any{
			map[string]any{"id": "baseline", "name": "System prompt", "tokens": 10, "color": "x"},
			map[string]any{"id": "conversation", "name": "Conversation", "tokens": 20, "color": "y"},
		},
	}) {
		t.Fatal("rich categories")
	}
}

func TestBuildContextCategoriesIncludesConversation(t *testing.T) {
	sections := []SystemSection{
		{ID: "baseline", Body: "abcdabcd"}, // 8 runes → 2 tokens
	}
	msgs := []llm.Message{{Role: "user", Content: []llm.Block{{Type: "text", Text: "xxxx"}}}}
	cats := BuildContextCategories(sections, msgs, 0)
	if len(cats) < 2 {
		t.Fatalf("cats=%v", cats)
	}
	if cats[0].ID != "baseline" || cats[0].Tokens != 2 {
		t.Fatalf("baseline=%+v", cats[0])
	}
	found := false
	for _, c := range cats {
		if c.ID == "conversation" && c.Tokens > 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing conversation in %+v", cats)
	}
}

func TestBuildContextUsageSnapshotOnAddUsage(t *testing.T) {
	s := &Session{}
	s.cfg.Store(&runtimeConfig{
		env:  map[string]string{"AGENTLOOP_CONTEXT_WINDOW": "100000"},
		spec: kernel.RuntimeSpec{},
	})
	s.SetCompactPolicy(kernel.CompactNormal)
	s.messages = []Message{newUserTextMessage("hello world from user")}
	s.addUsage(llm.Usage{InputTokens: 1200, OutputTokens: 10})
	usage := s.contextUsageForEmit()
	if usage == nil {
		t.Fatal("expected snapshot")
	}
	if usage["totalTokens"] != 1200 {
		t.Fatalf("totalTokens=%v", usage["totalTokens"])
	}
	cats, _ := usage["categories"].([]any)
	if len(cats) == 0 {
		t.Fatal("expected categories")
	}
	hasConv := false
	for _, item := range cats {
		row, _ := item.(map[string]any)
		if row["id"] == "conversation" {
			hasConv = true
		}
	}
	if !hasConv {
		t.Fatalf("categories=%v", cats)
	}
}
