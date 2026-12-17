package agentloop

import (
	"context"
	"errors"
	"strings"
	"testing"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/runner"
)

type assistantDeltas struct {
	added, updated int
	last           string
}

func runAssistantStream(t *testing.T, events []llm.StreamEvent) assistantDeltas {
	t.Helper()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-coalesce",
		CWD:       t.TempDir(),
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer:  &fakeStreamer{events: [][]llm.StreamEvent{events}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var got assistantDeltas
	_ = s.RunTurn(context.Background(), "hi", func(ev Event) error {
		switch ev.Type {
		case "item.started":
			if ev.Data["itemKind"] != "assistant" {
				return nil
			}
			got.added++
			if msg, _ := ev.Data["message"].(map[string]any); msg != nil {
				got.last = deltaText(msg)
			}
		case "item.delta":
			got.updated++
			if t, ok := ev.Data["text"].(string); ok {
				got.last = t
			}
		case "item.completed":
			if ev.Data["itemKind"] != "assistant" {
				return nil
			}
			got.updated++
			if msg, _ := ev.Data["message"].(map[string]any); msg != nil {
				got.last = deltaText(msg)
			}
		}
		return nil
	})
	return got
}

// TestStreamCoalescesTextDeltas 200 个切片在一个节流窗口内：首段 added、收尾一次 updated，正文完整。
func TestStreamCoalescesTextDeltas(t *testing.T) {
	events := make([]llm.StreamEvent, 0, 201)
	for i := 0; i < 200; i++ {
		events = append(events, llm.StreamEvent{Kind: "text_delta", Text: "x"})
	}
	events = append(events, llm.StreamEvent{Kind: "stop", StopReason: "end_turn"})
	got := runAssistantStream(t, events)
	if got.added != 1 || got.updated > 3 {
		t.Fatalf("added=%d updated=%d want 1 added and a handful of updates", got.added, got.updated)
	}
	if got.last != strings.Repeat("x", 200) {
		t.Fatalf("final text len=%d", len(got.last))
	}
}

// TestStreamFlushesOnNewline 每段换行都推一次，便于界面按行出字。
func TestStreamFlushesOnNewline(t *testing.T) {
	got := runAssistantStream(t, []llm.StreamEvent{
		{Kind: "text_delta", Text: "a"},
		{Kind: "text_delta", Text: "b\n"},
		{Kind: "text_delta", Text: "c\n"},
		{Kind: "stop", StopReason: "end_turn"},
	})
	// added(a) + updated(b\n) + updated(c\n) + 收尾 updated
	if got.added != 1 || got.updated != 3 || got.last != "ab\nc\n" {
		t.Fatalf("got %+v", got)
	}
}

// TestStreamFlushesPendingOnError 模型中途报错时，已收到但被节流的正文仍推出去。
func TestStreamFlushesPendingOnError(t *testing.T) {
	got := runAssistantStream(t, []llm.StreamEvent{
		{Kind: "text_delta", Text: "p1"},
		{Kind: "text_delta", Text: "p2"},
		{Kind: "error", Err: errors.New("upstream reset")},
	})
	if got.last != "p1p2" {
		t.Fatalf("got %+v", got)
	}
}
