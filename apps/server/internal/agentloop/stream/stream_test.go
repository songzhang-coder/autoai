package stream

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"testing"

	"autoai/agent/internal/agentloop/llm"
)

func feed(events ...llm.StreamEvent) <-chan llm.StreamEvent {
	ch := make(chan llm.StreamEvent, len(events))
	for _, ev := range events {
		ch <- ev
	}
	close(ch)
	return ch
}

type recorder struct {
	thinking, starts int
	texts            []string
}

func (r *recorder) hooks() Hooks {
	return Hooks{
		Thinking:  func() { r.thinking++ },
		TextStart: func() { r.starts++ },
		Text:      func(full string) error { r.texts = append(r.texts, full); return nil },
	}
}

func TestRunAssemblesTextThinkingAndTools(t *testing.T) {
	var r recorder
	res, err := Run(context.Background(), feed(
		llm.StreamEvent{Kind: "thinking_delta", Text: "hm"},
		llm.StreamEvent{Kind: "text_delta", Text: "a"},
		llm.StreamEvent{Kind: "text_delta", Text: "b"},
		llm.StreamEvent{Kind: "tool_start", ToolID: "t1", ToolName: "Read"},
		llm.StreamEvent{Kind: "tool_delta", PartialJSON: `{"file_path":`},
		llm.StreamEvent{Kind: "tool_delta", PartialJSON: `"a b.txt"}`},
		llm.StreamEvent{Kind: "tool_start", ToolID: "t2", ToolName: "Bash"},
		llm.StreamEvent{Kind: "tool_delta", PartialJSON: `{bad`},
		llm.StreamEvent{Kind: "tool_stop"},
		llm.StreamEvent{Kind: "usage", Usage: llm.Usage{InputTokens: 5, OutputTokens: 1}},
		llm.StreamEvent{Kind: "usage", Usage: llm.Usage{InputTokens: 9, OutputTokens: 2}},
		llm.StreamEvent{Kind: "stop", StopReason: "tool_use"},
	), r.hooks())
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "ab" || res.Thinking != "hm" || res.Stop != "tool_use" || res.Usage.InputTokens != 9 {
		t.Fatalf("res=%+v", res)
	}
	if got := fmt.Sprint(res.Tools); got != "[{t1 Read map[file_path:a b.txt]} {t2 Bash map[]}]" {
		t.Fatalf("tools=%s", got)
	}
	if r.thinking != 1 || r.starts != 1 || fmt.Sprint(r.texts) != "[a]" {
		t.Fatalf("hooks=%+v (second chunk is held by the coalescer)", r)
	}
}

func TestRunToolDeltaWithoutStartAndMissingID(t *testing.T) {
	res, err := Run(context.Background(), feed(
		llm.StreamEvent{Kind: "tool_delta", ToolName: "Glob", PartialJSON: `{"pattern":"*"}`},
		llm.StreamEvent{Kind: "tool_stop"},
	), Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 1 || res.Tools[0].Name != "Glob" || res.Tools[0].ID == "" || res.Tools[0].Input["pattern"] != "*" {
		t.Fatalf("tools=%+v", res.Tools)
	}
	if res.Stop != "end_turn" {
		t.Fatalf("default stop=%q", res.Stop)
	}
}

func TestRunErrorFlushesPendingAndDropsTools(t *testing.T) {
	var r recorder
	boom := errors.New("boom")
	res, err := Run(context.Background(), feed(
		llm.StreamEvent{Kind: "text_delta", Text: "p1"},
		llm.StreamEvent{Kind: "text_delta", Text: "p2"},
		llm.StreamEvent{Kind: "tool_start", ToolID: "t1", ToolName: "Read"},
		llm.StreamEvent{Kind: "tool_stop"},
		llm.StreamEvent{Kind: "error", Err: boom},
	), r.hooks())
	if !errors.Is(err, boom) || res.Tools != nil {
		t.Fatalf("err=%v tools=%v", err, res.Tools)
	}
	if fmt.Sprint(r.texts) != "[p1 p1p2]" {
		t.Fatalf("texts=%v", r.texts)
	}
}

func TestRunCancelKeepsCompletedTools(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan llm.StreamEvent, 4)
	ch <- llm.StreamEvent{Kind: "tool_start", ToolID: "t1", ToolName: "Read"}
	ch <- llm.StreamEvent{Kind: "tool_stop"}
	ch <- llm.StreamEvent{Kind: "tool_start", ToolID: "t2", ToolName: "Bash"}
	go func() {
		<-ctx.Done()
		ch <- llm.StreamEvent{Kind: "text_delta", Text: "late"}
		close(ch)
	}()
	hooks := Hooks{TextStart: func() {}, Thinking: func() {}}
	// 消费完缓冲的三个事件后取消；第四个事件到达时检测到 ctx 结束。
	go func() {
		for len(ch) > 0 {
			runtime.Gosched()
		}
		cancel()
	}()
	res, err := Run(ctx, ch, hooks)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
	if len(res.Tools) != 2 || res.Tools[0].ID != "t1" || res.Tools[1].ID != "t2" {
		t.Fatalf("tools=%+v (open tool is closed on cancel)", res.Tools)
	}
	if res.Text != "" {
		t.Fatalf("late text must not be assembled: %q", res.Text)
	}
}

func TestRunTextHookErrorAborts(t *testing.T) {
	stop := errors.New("sink closed")
	res, err := Run(context.Background(), feed(
		llm.StreamEvent{Kind: "tool_start", ToolID: "t1", ToolName: "Read"},
		llm.StreamEvent{Kind: "tool_stop"},
		llm.StreamEvent{Kind: "text_delta", Text: "x"},
		llm.StreamEvent{Kind: "text_delta", Text: "y"},
	), Hooks{Text: func(string) error { return stop }})
	if !errors.Is(err, stop) || res.Tools != nil || res.Text != "x" {
		t.Fatalf("err=%v res=%+v", err, res)
	}
}
