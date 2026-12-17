// Package stream 把一次模型流式响应组装成正文、思考与工具调用。
// 只依赖 llm 事件，不碰会话状态；界面推送经 Hooks 回调交给调用方。
package stream

import (
	"context"
	"encoding/json"
	"strings"

	"autoai/agent/internal/agentloop/llm"
	"github.com/google/uuid"
)

// ToolCall 是流里收齐的一次 tool_use。
type ToolCall struct {
	ID    string
	Name  string
	Input map[string]any
}

// Result 是一次流式响应的组装结果。
type Result struct {
	Text     string
	Thinking string
	// Tools 正常结束或被取消时为已收齐的调用；模型报错时为空。
	Tools []ToolCall
	Usage llm.Usage
	Stop  string
}

// Hooks 是流式过程中的界面回调，均可空。
type Hooks struct {
	// Thinking 每个思考切片调用一次（节流由调用方负责）。
	Thinking func()
	// TextStart 首段正文到达时调用。
	TextStart func()
	// Text 合并器决定推送时以累计正文调用；返回错误则中止本次流。
	Text func(full string) error
}

// Run 消费 ch 直到关闭或 ctx 结束。
// 返回错误时 Result 仍带已收到的正文、用量与停止原因；被取消时 Tools 为已收齐的调用。
func Run(ctx context.Context, ch <-chan llm.StreamEvent, h Hooks) (Result, error) {
	var text, thinking strings.Builder
	var res Result
	var current *ToolCall
	var currentJSON string
	res.Stop = "end_turn"
	coalescer := NewCoalescer()

	finishTool := func() {
		if current == nil {
			return
		}
		var parsed map[string]any
		if json.Unmarshal([]byte(currentJSON), &parsed) != nil {
			parsed = map[string]any{}
		}
		current.Input = parsed
		res.Tools = append(res.Tools, *current)
		current = nil
		currentJSON = ""
	}
	pushText := func() error {
		if h.Text == nil {
			return nil
		}
		return h.Text(text.String())
	}
	// flushPending 中断或出错时把已收到、尚未推送的正文推出去。
	flushPending := func() {
		if coalescer.TakePending() {
			_ = pushText()
		}
	}
	result := func() Result {
		res.Text = text.String()
		res.Thinking = thinking.String()
		return res
	}
	openTool := func(id, name string) {
		if id == "" {
			id = uuid.NewString()
		}
		current = &ToolCall{ID: id, Name: name}
	}

	for ev := range ch {
		if err := ctx.Err(); err != nil {
			flushPending()
			finishTool()
			return result(), err
		}
		switch ev.Kind {
		case "error":
			flushPending()
			res.Tools = nil
			return result(), ev.Err
		case "thinking_delta":
			thinking.WriteString(ev.Text)
			if h.Thinking != nil {
				h.Thinking()
			}
		case "text_delta":
			first := text.Len() == 0
			if first && h.TextStart != nil {
				h.TextStart()
			}
			text.WriteString(ev.Text)
			if !coalescer.Add(ev.Text, first) {
				continue
			}
			if err := pushText(); err != nil {
				res.Tools = nil
				return result(), err
			}
		case "tool_start":
			finishTool()
			openTool(ev.ToolID, ev.ToolName)
		case "tool_delta":
			if current == nil {
				openTool(ev.ToolID, ev.ToolName)
			}
			currentJSON += ev.PartialJSON
			if ev.ToolName != "" {
				current.Name = ev.ToolName
			}
			if ev.ToolID != "" {
				current.ID = ev.ToolID
			}
		case "tool_stop":
			finishTool()
		case "usage", "stop":
			if ev.Usage.InputTokens > 0 || ev.Usage.OutputTokens > 0 ||
				ev.Usage.CacheReadTokens > 0 || ev.Usage.CacheCreationTokens > 0 {
				res.Usage = ev.Usage
			}
			if ev.StopReason != "" {
				res.Stop = ev.StopReason
			}
		}
	}
	finishTool()
	if err := ctx.Err(); err != nil {
		flushPending()
		return result(), err
	}
	return result(), nil
}
