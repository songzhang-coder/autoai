package tools

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/desktop"
)

const maxResultChars = 32000

// ImageBlob 是工具结果里的一张图（截图进模型）。
type ImageBlob struct {
	MIME   string
	Base64 string
}

// Result 是工具执行结果。
type Result struct {
	Content string
	IsError bool
	Images  []ImageBlob
}

// PluginCallEvent 是绑定了页签的插件工具调用的一次阶段推送：页面把事件转给已挂载的页签内容。
type PluginCallEvent struct {
	CallID    string
	ToolUseID string
	Plugin    string
	Action    string
	View      string
	Phase     string
	Input     map[string]any
	Chunk     string
	Output    map[string]any
	Error     string
	// ToolType 通道可过滤的工具类型；file 表示按文件交付。
	ToolType string
}

const (
	PluginCallStart    = "start"
	PluginCallProgress = "progress"
	PluginCallResult   = "result"
)

// Context 是工具调用时的会话视图（禁止读 os.Environ 当 session 配置）。
type Context struct {
	SessionID      string
	UserID         string
	CWD            string
	Env            map[string]string
	EnabledPlugins []plugins.Package
	// Desktop 用户工作环境执行面（Bash/文件/画面）；生产路径由 channel Ensure 注入。
	Desktop desktop.Desktop
	// Skills 本轮可加载的技能（工作空间相对目录与终端绝对路径）。
	Skills []SkillRef
	// Worker 助手名下长任务。通道插件的命令不在这套工具里。
	Worker    bool
	ReadFiles *ReadFileCache
	// ToolUseID 为当前 tool_use.id。
	ToolUseID string
	// PluginAction 执行插件 runtime action，由宿主注入（channel.Manager → runtimepkg 执行引擎）。
	// progress 非空时脚本写进度文件，新增内容按块回调。
	PluginAction func(ctx context.Context, user, sessionID string, call PluginActionCall) (map[string]any, error)
	// EmitEvent 向会话插件广播事件（Emit 工具走这里），mode 为 request 或 notify。
	EmitEvent func(ctx context.Context, event string, payload map[string]any, mode string) (EventOutcome, error)
	// EmitPluginCall 把绑定 view 的插件动作阶段推给会话；提问用户走 RegisterForm / channel.reply。
	EmitPluginCall func(PluginCallEvent)
	// EmitChannelReply 推送 channel.reply 信封给通道 listen（IM / bot IM）；nil 表示不可用。
	EmitChannelReply func(data map[string]any)
	// TakeTextReply 助手本尊一回合只送达一条文字。返回 false 时本条不再推给用户。nil 表示不限制。
	TakeTextReply func() bool
	// StartLive 打开绑定桌面的实时活会话。text 是交给画面模型的任务。
	StartLive func(ctx context.Context, text string) error
	// SessionOps 跨会话列出 / 创建 / 查看历史（session MCP），由宿主注入。
	SessionOps SessionOps
	// DesktopOps 跨工作环境列表 / Ensure / Release（computer MCP 按次 deviceId），由宿主注入。
	DesktopOps DesktopOps
}

// Tool 是内置或 MCP 工具。
type Tool interface {
	Name() string
	Description() string
	InputSchema() map[string]any
	ConcurrencySafe() bool
	ReadOnly() bool
	Call(ctx context.Context, input map[string]any, tc *Context) Result
}

// InputAware 按入参判断只读/可否并行（Bash ls 对齐 TS isReadOnly）。
type InputAware interface {
	ReadOnlyInput(input map[string]any) bool
	ConcurrencySafeInput(input map[string]any) bool
}

// ToolReadOnly 优先用入参判断。
func ToolReadOnly(t Tool, input map[string]any) bool {
	if t == nil {
		return false
	}
	if a, ok := t.(InputAware); ok {
		return a.ReadOnlyInput(input)
	}
	return t.ReadOnly()
}

// ToolConcurrencySafe 优先用入参判断。
func ToolConcurrencySafe(t Tool, input map[string]any) bool {
	if t == nil {
		return false
	}
	if a, ok := t.(InputAware); ok {
		return a.ConcurrencySafeInput(input)
	}
	return t.ConcurrencySafe()
}

func truncateResult(s string) string {
	if len(s) <= maxResultChars {
		return s
	}
	return s[:maxResultChars] + "\n...[truncated]"
}

func stringInput(input map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := input[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func intInput(input map[string]any, key string, fallback int) int {
	switch v := input[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case json.Number:
		i, _ := v.Int64()
		return int(i)
	case string:
		// 模型有时把 timeout 写成字符串 "120000"。
		s := strings.TrimSpace(v)
		if s == "" {
			return fallback
		}
		i, err := strconv.Atoi(s)
		if err != nil {
			return fallback
		}
		return i
	default:
		return fallback
	}
}

func boolInput(input map[string]any, key string) bool {
	b, _ := input[key].(bool)
	return b
}

func objectSchema(props map[string]any, required []string) map[string]any {
	schema := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

const reasonSchemaDesc = "Why you are calling this tool now (one short sentence for the user)."

// reasonSchemaProp 可选 reason：模型说明为何调用；缺省不拦执行。
func reasonSchemaProp() map[string]any {
	return map[string]any{"type": "string", "description": reasonSchemaDesc}
}

// FlattenMCPEnvelope 把 Cursor ACP 记的 MCP 信封拆成扁平工具入参。
// 仅当顶层只有 args / providerIdentifier / toolName，且 args 为 object 时返回 args；否则原样返回。
func FlattenMCPEnvelope(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	nested, ok := input["args"].(map[string]any)
	if !ok || len(nested) == 0 {
		return input
	}
	for k := range input {
		switch k {
		case "args", "providerIdentifier", "toolName":
			continue
		default:
			return input
		}
	}
	return nested
}

// WithReasonProp 把可选 reason 并入 properties（不改 required）；已有同名字段时仍覆盖为统一描述，幂等。
func WithReasonProp(schema map[string]any) map[string]any {
	if schema == nil {
		return objectSchema(map[string]any{"reason": reasonSchemaProp()}, nil)
	}
	out := map[string]any{}
	for k, v := range schema {
		out[k] = v
	}
	props, _ := out["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	} else {
		cloned := map[string]any{}
		for k, v := range props {
			cloned[k] = v
		}
		props = cloned
	}
	props["reason"] = reasonSchemaProp()
	out["properties"] = props
	return out
}

func jsonResult(v any) string {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return ""
	}
	return string(raw)
}

// missingRequired 返回 schema.required 里入参缺失或为空串的第一个键；都齐时返回空串。
func missingRequired(schema map[string]any, input map[string]any) string {
	if schema == nil {
		return ""
	}
	var keys []string
	switch raw := schema["required"].(type) {
	case []string:
		keys = raw
	case []any:
		for _, item := range raw {
			if s, ok := item.(string); ok {
				keys = append(keys, s)
			}
		}
	}
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if input == nil {
			return key
		}
		v, ok := input[key]
		if !ok || v == nil {
			return key
		}
		if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
			return key
		}
	}
	return ""
}
