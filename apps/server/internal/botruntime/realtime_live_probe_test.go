package botruntime

import (
	"context"
	"os"
	"testing"
	"time"

	"autoai/agent/internal/agentloop/llm"
)

// 手工：RT_LIVE=1 go test ./internal/botruntime -run LiveRealtimeAppend -v -count=1
func TestLiveRealtimeAppend(t *testing.T) {
	if os.Getenv("RT_LIVE") != "1" {
		t.Skip("set RT_LIVE=1")
	}
	base := os.Getenv("RT_URL")
	if base == "" {
		base = "wss://203.0.113.46:8091/v1/realtime"
	}
	d, err := newRealtimeDriver(llm.Config{BaseURL: base, Model: "qwen3-omni"})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	res := d.Append(ctx, "", AppendTurn{
		Instructions: "Reply in one short English sentence. Do not call tools.",
		Input: []llm.Message{{
			Role: "user", Content: []llm.Block{{Type: "text", Text: "hi"}},
		}},
	})
	if res.Err != nil {
		t.Fatalf("append1: %v", res.Err)
	}
	t.Logf("append1 text=%q tools=%d", res.Text, len(res.ToolUses))
	if res.Text == "" && len(res.ToolUses) == 0 {
		t.Fatal("empty")
	}
	res2 := d.Append(ctx, "", AppendTurn{
		Instructions: "Reply in one short English sentence. Do not call tools.",
		Input: []llm.Message{{
			Role: "user", Content: []llm.Block{{Type: "text", Text: "say ok"}},
		}},
	})
	if res2.Err != nil {
		t.Fatalf("append2: %v", res2.Err)
	}
	t.Logf("append2 text=%q tools=%d", res2.Text, len(res2.ToolUses))
}

func TestLiveRealtimeToolRound(t *testing.T) {
	if os.Getenv("RT_LIVE") != "1" {
		t.Skip("set RT_LIVE=1")
	}
	base := os.Getenv("RT_URL")
	if base == "" {
		base = "wss://203.0.113.46:8091/v1/realtime"
	}
	d, err := newRealtimeDriver(llm.Config{BaseURL: base, Model: "qwen3-omni"})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	tools := []llm.ToolSpec{{
		Name:        "Reply",
		Description: "Send a short reply to the user",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"text": map[string]any{"type": "string"},
			},
			"required": []string{"text"},
		},
	}}
	res := d.Append(ctx, "", AppendTurn{
		Instructions: "You must call the Reply tool with a short greeting. Do not answer in plain text.",
		Input: []llm.Message{{
			Role: "user", Content: []llm.Block{{Type: "text", Text: "hi"}},
		}},
		Tools: tools,
	})
	if res.Err != nil {
		t.Fatalf("append tools: %v", res.Err)
	}
	t.Logf("tool round text=%q tools=%d", res.Text, len(res.ToolUses))
	if len(res.ToolUses) == 0 {
		t.Fatalf("want tool use, got text=%q", res.Text)
	}
	call := res.ToolUses[0]
	out := "ok"
	res2 := d.Append(ctx, "", AppendTurn{
		Instructions: "You must call the Reply tool with a short greeting. Do not answer in plain text.",
		Input: []llm.Message{{
			Role: "user",
			Content: []llm.Block{{
				Type: "tool_result", ToolUseID: call.ID, Content: out,
			}},
		}},
		Tools: tools,
	})
	if res2.Err != nil {
		t.Fatalf("tool output: %v", res2.Err)
	}
	t.Logf("after tool text=%q tools=%d", res2.Text, len(res2.ToolUses))
}
