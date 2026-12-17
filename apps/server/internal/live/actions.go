package live

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ToolEvents 把模型工具调用换成设备像素事件。坐标属于当前这张图。
func ToolEvents(name, args string) ([]map[string]any, error) {
	name = strings.TrimSpace(name)
	var in map[string]any
	if strings.TrimSpace(args) != "" {
		if err := json.Unmarshal([]byte(args), &in); err != nil {
			return nil, fmt.Errorf("工具参数不是 JSON")
		}
	}
	if in == nil {
		in = map[string]any{}
	}
	switch name {
	case "click":
		x, xok := num(in["x"])
		y, yok := num(in["y"])
		if !xok || !yok {
			return nil, fmt.Errorf("click 需要 x 和 y")
		}
		return []map[string]any{
			{"type": "pointer", "x": x, "y": y, "buttons": 1},
			{"type": "pointer", "x": x, "y": y, "buttons": 0},
		}, nil
	case "type":
		text := strings.TrimSpace(str(in["text"]))
		if text == "" {
			return nil, fmt.Errorf("type 需要 text")
		}
		return []map[string]any{{"type": "text", "text": text}}, nil
	case "key":
		code := strings.TrimSpace(str(in["code"]))
		if code == "" {
			return nil, fmt.Errorf("key 需要 code")
		}
		return []map[string]any{
			{"type": "key", "code": code, "down": true},
			{"type": "key", "code": code, "down": false},
		}, nil
	case "scroll":
		x, _ := num(in["x"])
		y, _ := num(in["y"])
		dy, ok := num(in["dy"])
		if !ok {
			return nil, fmt.Errorf("scroll 需要 dy")
		}
		return []map[string]any{{"type": "pointer", "x": x, "y": y, "wheelY": dy}}, nil
	default:
		return nil, fmt.Errorf("未知工具 %s", name)
	}
}

func num(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	default:
		return 0, false
	}
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// ToolSchemas 活会话声明给 Qwen3-Omni 的桌面工具。
func ToolSchemas() []map[string]any {
	obj := func(props map[string]any, required ...string) map[string]any {
		schema := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			schema["required"] = required
		}
		return schema
	}
	fn := func(name, desc string, params map[string]any) map[string]any {
		return map[string]any{
			"type":        "function",
			"name":        name,
			"description": desc,
			"parameters":  params,
		}
	}
	return []map[string]any{
		fn("click", "Click at x,y pixels of the current desktop image.", obj(map[string]any{
			"x": map[string]any{"type": "number"},
			"y": map[string]any{"type": "number"},
		}, "x", "y")),
		fn("type", "Type text at the current focus.", obj(map[string]any{
			"text": map[string]any{"type": "string"},
		}, "text")),
		fn("key", "Press a KeyboardEvent.code such as Enter or KeyA.", obj(map[string]any{
			"code": map[string]any{"type": "string"},
		}, "code")),
		fn("scroll", "Scroll at x,y. dy is wheel notches, positive moves content down.", obj(map[string]any{
			"x":  map[string]any{"type": "number"},
			"y":  map[string]any{"type": "number"},
			"dy": map[string]any{"type": "number"},
		}, "dy")),
	}
}

const instructions = "你正在看工作环境桌面的一张截图。坐标是这张图的像素，左上角为 0,0。需要操作时调用 click、type、key 或 scroll。这一轮只依据当前这张图；点完或说完后，下一轮会给你一张新图。"
