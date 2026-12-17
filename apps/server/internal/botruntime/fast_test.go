package botruntime

import (
	"context"
	"strings"
	"testing"

	agentlooptools "autoai/agent/internal/agentloop/tools"
)

func TestFormReplyForm(t *testing.T) {
	got := FormReply(map[string]any{
		"text": "请填", "kind": "form", "title": "职责",
		"questions": []any{map[string]any{"question": "盯什么？"}},
	})
	if got["kind"] != agentlooptools.ReplyKindForm {
		t.Fatalf("kind=%v", got["kind"])
	}
	if got["text"] != "请填" {
		t.Fatalf("text=%v", got["text"])
	}
	qs, ok := got["questions"].([]any)
	if !ok || len(qs) != 1 {
		t.Fatalf("questions=%v", got["questions"])
	}
}

func TestFastSecondReplyEndsTurn(t *testing.T) {
	h := &traceHost{}
	var replied bool
	out, end, failed := runTool(context.Background(), h, toolReply, map[string]any{"text": "正在打开"}, &replied)
	if failed || end || out != "ok" || !replied {
		t.Fatalf("first out=%q end=%v failed=%v replied=%v", out, end, failed, replied)
	}
	out, end, failed = runTool(context.Background(), h, toolReply, map[string]any{"text": "已经打开"}, &replied)
	if failed || !end || out == "ok" {
		t.Fatalf("second out=%q end=%v failed=%v", out, end, failed)
	}
}

type liveHost struct {
	traceHost
	task string
}

func (h *liveHost) Live(_ context.Context, text string) error {
	h.task = text
	return nil
}

func TestFastLiveQueuesTask(t *testing.T) {
	h := &liveHost{}
	out, end, failed := runTool(context.Background(), h, toolLive, map[string]any{"text": "打开浏览器访问百度"}, nil)
	if failed || end || h.task != "打开浏览器访问百度" || out == "" {
		t.Fatalf("out=%q end=%v failed=%v task=%q", out, end, failed, h.task)
	}
}

func TestFastBaselineAskWorker(t *testing.T) {
	if !strings.Contains(FastBaseline, "AskWorker") {
		t.Fatal("FastBaseline missing AskWorker")
	}
	if !strings.Contains(FastBaseline, "Allocate workers on demand") || !strings.Contains(FastBaseline, "AskWorker creates a new worker session") {
		t.Fatal("FastBaseline missing create-session path")
	}
	if strings.Contains(FastBaseline, "本轮派工") || !strings.Contains(FastBaseline, "WakeSession continues a session") || !strings.Contains(FastBaseline, "ListSessions lists worker sessions") || strings.Contains(FastBaseline, "including after a normal end") || strings.Contains(FastBaseline, "does not name a worker") {
		t.Fatal("FastBaseline missing continue-session path")
	}
	if strings.Contains(FastBaseline, "Short tasks: do them in this session") {
		t.Fatal("FastBaseline should not keep short-task ReAct path")
	}
}
