package tools

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// probeTool 记录调用顺序与并发峰值；readOnly 同时决定可否并行。
type probeTool struct {
	name     string
	readOnly bool
	panics   bool
	delay    time.Duration
	log      *probeLog
}

type probeLog struct {
	mu       sync.Mutex
	order    []string
	toolUses []string
	running  atomic.Int32
	peak     atomic.Int32
}

func (p probeTool) Name() string                { return p.name }
func (p probeTool) Description() string         { return p.name }
func (p probeTool) InputSchema() map[string]any { return objectSchema(map[string]any{}, nil) }
func (p probeTool) ConcurrencySafe() bool       { return p.readOnly }
func (p probeTool) ReadOnly() bool              { return p.readOnly }
func (p probeTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	n := p.log.running.Add(1)
	for {
		peak := p.log.peak.Load()
		if n <= peak || p.log.peak.CompareAndSwap(peak, n) {
			break
		}
	}
	defer p.log.running.Add(-1)
	if p.delay > 0 {
		time.Sleep(p.delay)
	}
	p.log.mu.Lock()
	p.log.order = append(p.log.order, fmt.Sprint(input["id"]))
	p.log.toolUses = append(p.log.toolUses, tc.ToolUseID)
	p.log.mu.Unlock()
	if p.panics {
		panic("boom")
	}
	return Result{Content: p.name + ":" + fmt.Sprint(input["id"])}
}

func call(id, name string) Call {
	return Call{ID: id, Name: name, Input: map[string]any{"id": id}}
}

// TestOrchestrateKeepsOrderAndPartitions 连续只读并行、写入串行，结果按调用顺序返回。
func TestOrchestrateKeepsOrderAndPartitions(t *testing.T) {
	log := &probeLog{}
	list := []Tool{
		probeTool{name: "R", readOnly: true, delay: 30 * time.Millisecond, log: log},
		probeTool{name: "W", log: log},
	}
	calls := []Call{call("1", "R"), call("2", "R"), call("3", "W"), call("4", "R")}
	out := Orchestrate(context.Background(), list, calls, &Context{})
	for i, o := range out {
		if o.Call.ID != calls[i].ID {
			t.Fatalf("outcome %d id=%s want %s", i, o.Call.ID, calls[i].ID)
		}
	}
	if got := out[2].Result.Content; got != "W:3" {
		t.Fatalf("write result=%q", got)
	}
	if log.peak.Load() != 2 {
		t.Fatalf("peak=%d want 2 (calls 1 and 2 parallel)", log.peak.Load())
	}
	order := fmt.Sprint(log.order)
	if order != "[1 2 3 4]" && order != "[2 1 3 4]" {
		t.Fatalf("order=%s: write must run after the read group and before the trailing read", order)
	}
}

// TestOrchestrateParallelCap 同组并行不超过 10 个。
func TestOrchestrateParallelCap(t *testing.T) {
	log := &probeLog{}
	list := []Tool{probeTool{name: "R", readOnly: true, delay: 20 * time.Millisecond, log: log}}
	calls := make([]Call, 0, 25)
	for i := 0; i < 25; i++ {
		calls = append(calls, call(fmt.Sprint(i), "R"))
	}
	Orchestrate(context.Background(), list, calls, &Context{})
	if peak := log.peak.Load(); peak > 10 || peak < 2 {
		t.Fatalf("peak=%d want 2..10", peak)
	}
}

// TestOrchestrateUnknownAndPanic 未知工具与 panic 都转成错误结果，其余调用照常执行。
func TestOrchestrateUnknownAndPanic(t *testing.T) {
	log := &probeLog{}
	list := []Tool{
		probeTool{name: "P", panics: true, log: log},
		probeTool{name: "W", log: log},
	}
	out := Orchestrate(context.Background(), list, []Call{call("1", "Nope"), call("2", "P"), call("3", "W")}, &Context{})
	if !out[0].Result.IsError || out[0].Result.Content != "unknown tool: Nope" {
		t.Fatalf("unknown=%+v", out[0].Result)
	}
	if !out[1].Result.IsError || out[1].Result.Content != "tool panicked" {
		t.Fatalf("panic=%+v", out[1].Result)
	}
	if out[2].Result.IsError || out[2].Result.Content != "W:3" {
		t.Fatalf("after panic=%+v", out[2].Result)
	}
}

// TestOrchestrateRejectsEmptyAndPlaceholderTool 空名 / 占位 "tool" 直接拒，不进 registry。
func TestOrchestrateRejectsEmptyAndPlaceholderTool(t *testing.T) {
	log := &probeLog{}
	list := []Tool{probeTool{name: "W", log: log}}
	out := Orchestrate(context.Background(), list, []Call{
		{ID: "1", Name: "", Input: map[string]any{}},
		{ID: "2", Name: "tool", Input: map[string]any{}},
		call("3", "W"),
	}, &Context{})
	if !out[0].Result.IsError || !strings.Contains(out[0].Result.Content, "invalid tool call") {
		t.Fatalf("empty=%+v", out[0].Result)
	}
	if !out[1].Result.IsError || !strings.Contains(out[1].Result.Content, "invalid tool call") {
		t.Fatalf("placeholder=%+v", out[1].Result)
	}
	if out[2].Result.IsError || out[2].Result.Content != "W:3" {
		t.Fatalf("after reject=%+v", out[2].Result)
	}
}

// TestOrchestrateCtxCancelMarksRemaining 取消后未开跑的调用标 interrupted。
func TestOrchestrateCtxCancelMarksRemaining(t *testing.T) {
	log := &probeLog{}
	list := []Tool{probeTool{name: "W", delay: 50 * time.Millisecond, log: log}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out := Orchestrate(ctx, list, []Call{call("1", "W"), call("2", "W")}, &Context{})
	for i, o := range out {
		if !o.Result.IsError || o.Result.Content != "interrupted by user message" {
			t.Fatalf("call %d=%+v", i, o.Result)
		}
	}
}

// TestOrchestrateInjectsToolUseID 每次调用的上下文带当前 tool_use id，且不改调用方的上下文。
func TestOrchestrateInjectsToolUseID(t *testing.T) {
	log := &probeLog{}
	list := []Tool{probeTool{name: "W", log: log}}
	tc := &Context{SessionID: "s"}
	Orchestrate(context.Background(), list, []Call{call("a", "W"), call("b", "W")}, tc)
	if fmt.Sprint(log.toolUses) != "[a b]" {
		t.Fatalf("toolUses=%v", log.toolUses)
	}
	if tc.ToolUseID != "" {
		t.Fatalf("caller context mutated: %q", tc.ToolUseID)
	}
}
