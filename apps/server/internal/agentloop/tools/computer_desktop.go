package tools

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"autoai/agent/internal/desktop"
)

// computerToolSpec 平台 Computer* 工具定义：名称、对应的运行时原语、只读标记、说明与参数格式。
type computerToolSpec struct {
	Name        string         `json:"name"`
	Action      string         `json:"action"`
	ReadOnly    bool           `json:"readOnly"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

//go:embed computer_tools.json
var computerToolsJSON []byte

// computerDesktopTool 平台实现的 Computer* 工具，经 computer MCP 提供。
// Linux / 本机 / 安卓客户端一律经 Desktop.ComputerAction → runtime.computer.action；
// 控件树在执行目标内解析，截图/键鼠与 rc 共用 Backend。
type computerDesktopTool struct {
	spec computerToolSpec
}

// ComputerTools 返回 computer MCP 提供的全部 Computer* 工具（定义内嵌于 computer_tools.json）。
func ComputerTools() []Tool {
	var specs []computerToolSpec
	if err := json.Unmarshal(computerToolsJSON, &specs); err != nil {
		panic("computer_tools.json: " + err.Error())
	}
	out := make([]Tool, 0, len(specs))
	for _, spec := range specs {
		out = append(out, computerDesktopTool{spec: spec})
	}
	return out
}

func (t computerDesktopTool) Name() string        { return t.spec.Name }
func (t computerDesktopTool) Description() string { return t.spec.Description }
func (t computerDesktopTool) InputSchema() map[string]any {
	if t.spec.InputSchema != nil {
		return withDeviceIdProp(t.spec.InputSchema)
	}
	return withDeviceIdProp(objectSchema(map[string]any{}, nil))
}
func (t computerDesktopTool) ConcurrencySafe() bool { return false }
func (t computerDesktopTool) ReadOnly() bool        { return t.spec.ReadOnly }

func (t computerDesktopTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	if missing := missingRequired(t.spec.InputSchema, input); missing != "" {
		return Result{Content: missing + " is required", IsError: true}
	}
	desk, release, fail := resolveDesktop(ctx, tc, input, desktop.RCProtocol)
	if fail.IsError {
		return fail
	}
	defer release()
	return computerCall(ctx, tc, desk, strings.TrimSpace(t.spec.Action), input)
}

// computerCall 把 Computer* 转到会话工作空间的 runtime.computer.action。
func computerCall(ctx context.Context, tc *Context, desk desktop.Desktop, action string, input map[string]any) Result {
	res, err := desk.ComputerAction(ctx, action, input)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	inner, _ := res["result"].(map[string]any)
	okFlag, _ := res["ok"].(bool)
	if inner == nil {
		if okFlag {
			inner = map[string]any{}
		} else {
			msg := strings.TrimSpace(stringFromAny(res["error"]))
			if msg == "" {
				msg = strings.TrimSpace(stringFromAny(res["message"]))
			}
			if msg == "" {
				msg = "computer action failed"
			}
			return Result{Content: msg, IsError: true}
		}
	}
	out := map[string]any{"ok": okFlag}
	for k, v := range inner {
		out[k] = v
	}
	if _, has := out["mode"]; !has {
		out["mode"] = "ax"
	}
	if action == "listApps" {
		if _, has := out["apps"]; !has {
			out["apps"] = []any{}
		}
	}
	if action == "getState" || action == "act" {
		if text := stringFromAny(inner["text"]); text != "" {
			out["text"] = text
		}
		if _, has := out["message"]; !has {
			out["message"] = "screenshot; click x,y in screenshotWidth x screenshotHeight, or elementIndex"
		}
	}
	isErr := !okFlag
	if action == "act" {
		if acted, ok := inner["acted"].(bool); ok {
			isErr = !acted
		}
	}
	return Result{Content: jsonResult(out), Images: imagesFromComputer(res), IsError: isErr}
}

// imagesFromComputer 解析 runtime.computer.result 回包里的截图。
func imagesFromComputer(res map[string]any) []ImageBlob {
	arr, _ := res["images"].([]any)
	if len(arr) == 0 {
		return nil
	}
	out := make([]ImageBlob, 0, len(arr))
	for _, item := range arr {
		m, _ := item.(map[string]any)
		if m == nil {
			continue
		}
		b64 := strings.TrimSpace(stringFromAny(m["base64"]))
		if b64 == "" {
			continue
		}
		mime := strings.TrimSpace(stringFromAny(m["mime"]))
		if mime == "" {
			mime = strings.TrimSpace(stringFromAny(m["mimeType"]))
		}
		if mime == "" {
			mime = "image/jpeg"
		}
		out = append(out, ImageBlob{MIME: mime, Base64: b64})
	}
	return out
}

func stringFromAny(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case fmt.Stringer:
		return t.String()
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return t.String()
	default:
		return ""
	}
}

func floatFromAny(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f
	default:
		return 0
	}
}
