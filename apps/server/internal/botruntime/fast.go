package botruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"autoai/agent/internal/agentloop/llm"

	"github.com/google/uuid"
)

const maxFastToolRounds = 8

// RunTurn 快速模式一轮：追加用户/wake 文本 → response → 窄工具 → 再追加 tool 结果，最多若干轮。
func RunTurn(ctx context.Context, driver AppendDriver, host Host, userText, beat string) error {
	if driver == nil || host == nil {
		return fmt.Errorf("botruntime: missing driver or host")
	}
	env, err := host.LoadEnv(ctx)
	if err != nil {
		return err
	}
	kind, _, convID := HandleFromEnv(env)
	if kind == "" {
		kind = driver.Kind()
	}
	_ = host.SaveEnv(ctx, HandlePatch(kind, "", convID))
	instructions := buildInstructions(host.Duty(), host.MemorySummary())

	delta := strings.TrimSpace(userText)
	if delta == "" {
		delta = "(empty)"
	}
	input := []llm.Message{{
		Role:    "user",
		Content: []llm.Block{{Type: "text", Text: labelBeat(beat) + delta}},
	}}
	tools := fastToolSpecs()

	var replied bool
	for round := 0; round < maxFastToolRounds; round++ {
		host.NotePhase(ctx, "calling_model", "")
		slog.Info("botruntime append", "kind", kind, "round", round, "beat", beat)
		res := appendWithReopen(ctx, driver, AppendTurn{
			Instructions: instructions,
			Input:        input,
			Tools:        tools,
			MaxTokens:    4096,
		})
		if res.Err != nil {
			slog.Warn("botruntime append failed", "kind", kind, "round", round, "err", res.Err)
			_ = host.Reply(ctx, map[string]any{
				"kind": "text",
				"text": "这轮没接上模型：" + truncateErr(res.Err, 160),
			})
			return res.Err
		}
		// 模型可能只出文本不调 Reply：仍推一条可见回复。
		if len(res.ToolUses) == 0 {
			if replied {
				return nil
			}
			if t := strings.TrimSpace(res.Text); t != "" {
				_ = host.Reply(ctx, map[string]any{"kind": "text", "text": t})
				return nil
			}
			slog.Warn("botruntime empty model output", "kind", kind, "round", round, "beat", beat)
			_ = host.Reply(ctx, map[string]any{
				"kind": "text",
				"text": "这轮模型没有返回文本。Realtime 线路已通，请再发一句或检查上游是否只支持语音模态。",
			})
			return fmt.Errorf("realtime empty response")
		}
		var results []llm.Block
		stopAfterTools := false
		seenCall := map[string]struct{}{}
		for _, call := range res.ToolUses {
			if strings.TrimSpace(call.ID) == "" {
				call.ID = uuid.NewString()
			}
			if _, ok := seenCall[call.ID]; ok {
				continue
			}
			seenCall[call.ID] = struct{}{}
			out, end := dispatchTool(ctx, host, call, &replied)
			results = append(results, llm.Block{
				Type:      "tool_result",
				ToolUseID: call.ID,
				Content:   out,
			})
			if end {
				stopAfterTools = true
			}
		}
		input = []llm.Message{{Role: "user", Content: results}}
		if stopAfterTools {
			// 本回合已经开口，或 Emit session.sleep：把 output 写回上游后结束，不再 create。
			settled := appendWithReopen(ctx, driver, AppendTurn{Input: input, SettleOnly: true})
			if settled.Err != nil {
				slog.Warn("botruntime settle tool output", "kind", kind, "err", settled.Err)
				return settled.Err
			}
			return nil
		}
	}
	if len(input) > 0 {
		settled := appendWithReopen(ctx, driver, AppendTurn{Input: input, SettleOnly: true})
		if settled.Err != nil {
			slog.Warn("botruntime settle tool output", "kind", kind, "err", settled.Err)
			return settled.Err
		}
	}
	slog.Warn("botruntime: max tool rounds", "beat", beat)
	return nil
}

func appendWithReopen(ctx context.Context, driver AppendDriver, turn AppendTurn) AppendResult {
	res := driver.Append(ctx, "", turn)
	if res.Err == nil || !IsRealtimeSessionDead(res.Err) {
		return res
	}
	reopener, ok := driver.(sessionReopener)
	if !ok {
		return res
	}
	if err := reopener.Reopen(); err != nil {
		return AppendResult{Err: err}
	}
	return driver.Append(ctx, "", turn)
}

func truncateErr(err error, max int) string {
	if err == nil {
		return ""
	}
	s := strings.TrimSpace(err.Error())
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

func labelBeat(beat string) string {
	beat = strings.TrimSpace(beat)
	switch beat {
	case "intro":
		return "【开工】"
	case "wake":
		return "【wake】"
	case "voice_handoff":
		return "【语音交接】"
	default:
		return ""
	}
}

func buildInstructions(duty, memory string) string {
	var b strings.Builder
	b.WriteString(FastBaseline)
	if d := strings.TrimSpace(duty); d != "" {
		b.WriteString("\n\n# Session rules\n")
		b.WriteString(d)
	}
	if m := strings.TrimSpace(memory); m != "" {
		b.WriteString("\n\n# Memory\n")
		b.WriteString(m)
	}
	return b.String()
}

func dispatchTool(ctx context.Context, host Host, call llm.Block, replied *bool) (output string, endTurn bool) {
	name := strings.TrimSpace(call.Name)
	in := call.Input
	if in == nil {
		in = map[string]any{}
	}
	callID := strings.TrimSpace(call.ID)
	if callID == "" {
		callID = uuid.NewString()
	}
	host.NoteToolStart(ctx, callID, name, in)
	started := time.Now()
	out, end, failed := runTool(ctx, host, name, in, replied)
	host.NoteToolResult(ctx, callID, name, out, failed, int(time.Since(started).Milliseconds()))
	return out, end
}

func runTool(ctx context.Context, host Host, name string, in map[string]any, replied *bool) (output string, endTurn bool, failed bool) {
	switch name {
	case toolReply:
		if replied != nil && *replied {
			return "this turn already sent its Reply; Emit session.sleep", true, false
		}
		if replied != nil {
			*replied = true
		}
		if err := host.Reply(ctx, FormReply(in)); err != nil {
			return "Reply error: " + err.Error(), false, true
		}
		return "ok", false, false
	case toolLive:
		text := str(in["text"])
		if text == "" {
			return "Live: text is required", false, true
		}
		if err := host.Live(ctx, text); err != nil {
			return "Live error: " + err.Error(), false, true
		}
		return "live queued", false, false
	case toolAskWorker:
		req := str(in["request"])
		id, err := host.AskWorker(ctx, req)
		if err != nil {
			return "AskWorker error: " + err.Error(), false, true
		}
		return "started taskSessionId=" + id, false, false
	case toolListSessions:
		rows, err := host.ListSessions(ctx)
		if err != nil {
			return "ListSessions error: " + err.Error(), false, true
		}
		raw, _ := json.Marshal(rows)
		return string(raw), false, false
	case toolViewSession:
		row, err := host.ViewSession(ctx, str(in["sessionId"]))
		if err != nil {
			return "ViewSession error: " + err.Error(), false, true
		}
		raw, _ := json.Marshal(row)
		return string(raw), false, false
	case toolWakeSession:
		if err := host.WakeSession(ctx, str(in["sessionId"]), str(in["text"])); err != nil {
			return "WakeSession error: " + err.Error(), false, true
		}
		return "ok", false, false
	case toolAppendSession:
		if err := host.AppendSession(ctx, str(in["sessionId"]), str(in["text"])); err != nil {
			return "AppendSession error: " + err.Error(), false, true
		}
		return "ok", false, false
	case toolEmit:
		emitName := str(in["name"])
		if err := host.Emit(ctx, emitName, in); err != nil {
			return "Emit error: " + err.Error(), false, true
		}
		if emitName == EmitSessionSleep {
			return "ok", true, false
		}
		return "ok", false, false
	default:
		return "unknown tool " + name, false, true
	}
}
