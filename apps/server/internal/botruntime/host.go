package botruntime

import (
	"context"

	agentlooptools "autoai/agent/internal/agentloop/tools"
)

// Host 平台能力：Reply、会话 MCP、Emit、句柄落库、执行页工具流水。
type Host interface {
	Reply(ctx context.Context, data map[string]any) error
	Live(ctx context.Context, text string) error
	AskWorker(ctx context.Context, request string) (taskSessionID string, err error)
	ListSessions(ctx context.Context) ([]map[string]any, error)
	ViewSession(ctx context.Context, sessionID string) (map[string]any, error)
	WakeSession(ctx context.Context, sessionID, text string) error
	AppendSession(ctx context.Context, sessionID, text string) error
	Emit(ctx context.Context, name string, args map[string]any) error
	LoadEnv(ctx context.Context) (map[string]string, error)
	SaveEnv(ctx context.Context, patch map[string]string) error
	// NotePhase 推进执行页状态行（calling_model / executing_tools）。
	NotePhase(ctx context.Context, phase, detail string)
	// NoteToolStart / NoteToolResult 推 item.started|completed，供执行页工具流水。
	NoteToolStart(ctx context.Context, callID, name string, input map[string]any)
	NoteToolResult(ctx context.Context, callID, name, output string, failed bool, durationMs int)
	Duty() string
	MemorySummary() string
}

// Emit 常用名与 agentloop 对齐。
const (
	EmitSessionSleep = "session.sleep"
	EmitSessionCron  = "session.cron"
	EmitSessionDuty  = "session.duty"
)

// FormReply 把 Reply 工具参数转成 Host.Reply 入参（form 由 Host 走 RegisterForm）。
func FormReply(input map[string]any) map[string]any {
	out := map[string]any{"kind": agentlooptools.ReplyKindText, "text": str(input["text"])}
	kind := str(input["kind"])
	if kind == "" {
		kind = str(input["type"])
	}
	if kind == "form" || kind == agentlooptools.ReplyKindForm {
		out["kind"] = agentlooptools.ReplyKindForm
		if t := str(input["title"]); t != "" {
			out["title"] = t
		}
		if qs, ok := input["questions"]; ok {
			out["questions"] = qs
		}
		if f, ok := input["fields"]; ok {
			out["fields"] = f
		}
	}
	return out
}

func str(v any) string {
	s, _ := v.(string)
	return s
}
