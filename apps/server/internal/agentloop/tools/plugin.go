package tools

import (
	"context"

	"autoai/agent/internal/agentloop/plugins"
)

const openUrlName = plugins.OpenURLTool

type openUrlTool struct{}

func (openUrlTool) Name() string { return openUrlName }
func (openUrlTool) Description() string {
	return "Open an http(s) URL in headed Chromium via CDP (optional deviceId from ListTerminals; default session-bound). Returns interactive refs + screenshot; continue with BrowserObserve / BrowserAct."
}
func (openUrlTool) InputSchema() map[string]any {
	return withDeviceIdProp(objectSchema(map[string]any{
		"url": map[string]any{"type": "string", "description": "http(s) URL to open"},
	}, []string{"url"}))
}
func (openUrlTool) ConcurrencySafe() bool { return false }
func (openUrlTool) ReadOnly() bool        { return false }

func (openUrlTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	rawURL := stringInput(input, "url")
	if rawURL == "" {
		return Result{Content: "url is required", IsError: true}
	}
	in := map[string]any{"url": rawURL}
	if id := stringInput(input, "deviceId"); id != "" {
		in["deviceId"] = id
	}
	return browserCall(ctx, tc, "navigate", in)
}
