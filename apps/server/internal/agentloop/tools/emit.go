package tools

import (
	"context"
	"encoding/json"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/kernel"
)

// EventOutcome 一次事件广播的结果：request 模式 Result 为订阅者返回值，NoSubscriber 表示会话里没有插件订阅该事件；
// notify 模式 Delivered 为投递到的订阅者数。
type EventOutcome struct {
	Result       map[string]any `json:"result,omitempty"`
	Delivered    int            `json:"delivered"`
	NoSubscriber bool           `json:"noSubscriber,omitempty"`
}

type emitTool struct{}

func (emitTool) Name() string { return plugins.EmitTool }
func (emitTool) Description() string {
	return "Broadcast an event to the session's plugins. Plugins subscribe to events (see their skills for event names and payloads). " +
		"mode=request (default) runs the first matching subscriber and returns its result; mode=notify delivers to every subscriber and returns at once."
}
func (emitTool) InputSchema() map[string]any {
	return objectSchema(map[string]any{
		"event":   map[string]any{"type": "string", "description": "event name, e.g. file.open"},
		"payload": map[string]any{"type": "object", "description": "event payload defined by the subscribing plugin's skill"},
		"mode":    map[string]any{"type": "string", "enum": []string{kernel.EventRequest, kernel.EventNotify}, "description": "request (default) or notify"},
	}, []string{"event"})
}
func (emitTool) ConcurrencySafe() bool { return false }
func (emitTool) ReadOnly() bool        { return false }

func (emitTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	event := stringInput(input, "event")
	if event == "" {
		return Result{Content: "event is required", IsError: true}
	}
	mode := stringInput(input, "mode")
	if mode == "" {
		mode = kernel.EventRequest
	}
	if mode != kernel.EventRequest && mode != kernel.EventNotify {
		return Result{Content: "mode must be request or notify", IsError: true}
	}
	payload, _ := input["payload"].(map[string]any)
	if payload == nil {
		payload = map[string]any{}
	}
	if tc == nil || tc.EmitEvent == nil {
		return Result{Content: "event bus is not configured for this session", IsError: true}
	}
	out, err := tc.EmitEvent(ctx, event, payload, mode)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	if out.NoSubscriber {
		return Result{Content: "no plugin in this session subscribes to " + event, IsError: true}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	return Result{Content: string(raw)}
}
