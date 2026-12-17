package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// PluginActionCall 一次插件动作调用：Input 为入参，Progress 接收动作进度。
type PluginActionCall struct {
	Plugin   string
	Action   string
	Input    map[string]any
	Progress func(chunk string)
}

// InvokeAction 以 tc 的会话执行插件动作（事件投递用）。
func InvokeAction(ctx context.Context, tc *Context, plugin, action string, input map[string]any) (map[string]any, error) {
	if tc == nil || tc.PluginAction == nil {
		return nil, errors.New("plugin action runtime is not configured")
	}
	view, toolType, ok := actionSpec(tc, plugin, action)
	if !ok {
		return nil, fmt.Errorf("插件 %s 未声明动作 %s", plugin, action)
	}
	call := bindCall(tc, plugin, action, view, toolType)
	req := PluginActionCall{Plugin: plugin, Action: action, Input: input}
	if call != nil {
		call.emit(PluginCallEvent{Phase: PluginCallStart, Input: input, ToolType: toolType})
		req.Progress = func(chunk string) { call.emit(PluginCallEvent{Phase: PluginCallProgress, Chunk: chunk}) }
	}
	data, err := tc.PluginAction(ctx, tc.UserID, tc.SessionID, req)
	if call != nil {
		if err != nil {
			call.emit(PluginCallEvent{Phase: PluginCallResult, Error: err.Error()})
		} else {
			call.emit(PluginCallEvent{Phase: PluginCallResult, Output: data})
		}
	}
	return data, err
}

// actionSpec 会话插件里该动作绑定的页签与通道工具类型。
func actionSpec(tc *Context, plugin, action string) (view, toolType string, ok bool) {
	for _, pkg := range tc.EnabledPlugins {
		if pkg.Name != plugin {
			continue
		}
		spec, found := pkg.Manifest.AutoAI.Runtime.Actions[action]
		return strings.TrimSpace(spec.View), strings.TrimSpace(spec.ToolType), found
	}
	return "", "", false
}

// boundCall 把一次动作调用的各阶段推给订阅方。
type boundCall struct {
	base PluginCallEvent
	sink func(PluginCallEvent)
}

// bindCall 仅在动作声明了 view 且宿主提供推送通道时建立绑定。
func bindCall(tc *Context, plugin, action, view, toolType string) *boundCall {
	if view == "" || tc.EmitPluginCall == nil {
		return nil
	}
	return &boundCall{
		base: PluginCallEvent{
			CallID:    uuid.NewString(),
			ToolUseID: tc.ToolUseID,
			Plugin:    plugin,
			Action:    action,
			View:      view,
			ToolType:  toolType,
		},
		sink: tc.EmitPluginCall,
	}
}

func (c *boundCall) emit(ev PluginCallEvent) {
	ev.CallID, ev.ToolUseID = c.base.CallID, c.base.ToolUseID
	ev.Plugin, ev.Action, ev.View = c.base.Plugin, c.base.Action, c.base.View
	if ev.ToolType == "" {
		ev.ToolType = c.base.ToolType
	}
	c.sink(ev)
}
