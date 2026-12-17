package tools

import (
	"context"
	"strings"
	"sync"
)

const maxConcurrent = 10

// Call 描述一次待执行的 tool_use。
type Call struct {
	ID    string
	Name  string
	Input map[string]any
}

// Outcome 是一次工具执行结果。
type Outcome struct {
	Call   Call
	Result Result
}

// invalidToolName 空名或占位名 "tool"：模型 schema 崩了，直接拒，不进 registry。
func invalidToolName(name string) bool {
	n := strings.TrimSpace(name)
	return n == "" || strings.EqualFold(n, "tool")
}

func rejectInvalidTool(call Call) Outcome {
	got := strings.TrimSpace(call.Name)
	if got == "" {
		got = "(empty)"
	}
	return Outcome{Call: call, Result: Result{
		Content: "invalid tool call: use a real tool name (Read, Grep, Glob, Bash, Edit, Write, Emit, …); got " + got + ". Resend with the correct name and arguments.",
		IsError: true,
	}}
}

func interruptedTool(call Call) Outcome {
	return Outcome{Call: call, Result: Result{Content: "interrupted by user message", IsError: true}}
}

// Orchestrate 按到达顺序分区：连续只读并行，写入串行。
// ctx 取消时，尚未开跑的调用标为 interrupted，已开跑的随各自 ctx 收口。
func Orchestrate(ctx context.Context, tools []Tool, calls []Call, tc *Context) []Outcome {
	byName := map[string]Tool{}
	for _, t := range tools {
		byName[t.Name()] = t
	}
	out := make([]Outcome, len(calls))
	i := 0
	for i < len(calls) {
		if ctx.Err() != nil {
			for ; i < len(calls); i++ {
				out[i] = interruptedTool(calls[i])
			}
			break
		}
		if invalidToolName(calls[i].Name) {
			out[i] = rejectInvalidTool(calls[i])
			i++
			continue
		}
		t := lookupTool(byName, calls[i].Name)
		if t != nil && ToolConcurrencySafe(t, calls[i].Input) && ToolReadOnly(t, calls[i].Input) {
			j := i
			for j < len(calls) {
				if invalidToolName(calls[j].Name) {
					break
				}
				nt := lookupTool(byName, calls[j].Name)
				if nt == nil || !ToolConcurrencySafe(nt, calls[j].Input) || !ToolReadOnly(nt, calls[j].Input) {
					break
				}
				j++
			}
			runParallel(ctx, byName, calls[i:j], out[i:j], tc)
			i = j
			continue
		}
		out[i] = runOne(ctx, t, calls[i], tc)
		i++
	}
	return out
}

func runParallel(ctx context.Context, byName map[string]Tool, calls []Call, slot []Outcome, tc *Context) {
	sem := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup
	for i, call := range calls {
		i, call := i, call
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			slot[i] = runOne(ctx, lookupTool(byName, call.Name), call, tc)
		}()
	}
	wg.Wait()
}

func runOne(ctx context.Context, t Tool, call Call, tc *Context) Outcome {
	if invalidToolName(call.Name) {
		return rejectInvalidTool(call)
	}
	if ctx.Err() != nil {
		return interruptedTool(call)
	}
	if t == nil {
		return Outcome{Call: call, Result: Result{Content: "unknown tool: " + call.Name, IsError: true}}
	}
	local := tc
	if tc != nil {
		cp := *tc
		cp.ToolUseID = call.ID
		local = &cp
	}
	var result Result
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				result = Result{Content: "tool panicked", IsError: true}
			}
		}()
		result = t.Call(ctx, call.Input, local)
	}()
	return Outcome{Call: call, Result: result}
}
