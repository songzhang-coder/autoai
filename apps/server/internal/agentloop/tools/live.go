package tools

import "context"

type liveTool struct{}

func (liveTool) Name() string { return "Live" }
func (liveTool) Description() string {
	return "Drive the bound desktop on the realtime live session. Pass the task in text. " +
		"The live session sees the current screen and uses click, type, key, and scroll. " +
		"Use this to open a page or act on the screen."
}
func (liveTool) InputSchema() map[string]any {
	return objectSchema(map[string]any{
		"text": map[string]any{"type": "string", "description": "What to do on the current desktop"},
	}, []string{"text"})
}
func (liveTool) ConcurrencySafe() bool { return false }
func (liveTool) ReadOnly() bool        { return false }

func (liveTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	text := stringInput(input, "text")
	if text == "" {
		return Result{Content: "text is required", IsError: true}
	}
	if tc == nil || tc.StartLive == nil {
		return Result{Content: "live desktop is not configured for this session", IsError: true}
	}
	if err := tc.StartLive(ctx, text); err != nil {
		return Result{Content: "Live error: " + err.Error(), IsError: true}
	}
	return Result{Content: "live started: " + text}
}
