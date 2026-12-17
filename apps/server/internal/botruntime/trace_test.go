package botruntime

import (
	"context"
	"testing"

	"autoai/agent/internal/agentloop/llm"
)

type traceHost struct {
	phases []string
	starts []string
	ends   []string
}

func (h *traceHost) Reply(context.Context, map[string]any) error { return nil }
func (h *traceHost) Live(context.Context, string) error          { return nil }
func (h *traceHost) AskWorker(context.Context, string) (string, error) {
	return "task-1", nil
}
func (h *traceHost) ListSessions(context.Context) ([]map[string]any, error) { return nil, nil }
func (h *traceHost) ViewSession(context.Context, string) (map[string]any, error) {
	return map[string]any{"sessionId": "s"}, nil
}
func (h *traceHost) WakeSession(context.Context, string, string) error   { return nil }
func (h *traceHost) AppendSession(context.Context, string, string) error { return nil }
func (h *traceHost) Emit(context.Context, string, map[string]any) error  { return nil }
func (h *traceHost) LoadEnv(context.Context) (map[string]string, error) {
	return map[string]string{}, nil
}
func (h *traceHost) SaveEnv(context.Context, map[string]string) error { return nil }
func (h *traceHost) NotePhase(_ context.Context, phase, _ string) {
	h.phases = append(h.phases, phase)
}
func (h *traceHost) NoteToolStart(_ context.Context, callID, name string, _ map[string]any) {
	h.starts = append(h.starts, name+":"+callID)
}
func (h *traceHost) NoteToolResult(_ context.Context, callID, name, _ string, _ bool, _ int) {
	h.ends = append(h.ends, name+":"+callID)
}
func (h *traceHost) Duty() string          { return "" }
func (h *traceHost) MemorySummary() string { return "" }

func TestDispatchToolEmitsStartAndResult(t *testing.T) {
	h := &traceHost{}
	out, end := dispatchTool(context.Background(), h, llm.Block{
		Type:  "tool_use",
		ID:    "call-1",
		Name:  toolListSessions,
		Input: map[string]any{},
	}, nil)
	if end {
		t.Fatal("ListSessions should not end turn")
	}
	if out == "" {
		t.Fatal("expected tool output")
	}
	if len(h.starts) != 1 || h.starts[0] != "ListSessions:call-1" {
		t.Fatalf("starts=%v", h.starts)
	}
	if len(h.ends) != 1 || h.ends[0] != "ListSessions:call-1" {
		t.Fatalf("ends=%v", h.ends)
	}
}
