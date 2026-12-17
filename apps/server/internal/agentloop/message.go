package agentloop

import (
	"encoding/json"
	"strings"
	"time"

	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/common/tooltitle"

	"github.com/google/uuid"
)

// Block 是 Anthropic 风格内容块，与前端 conversation.delta 对齐。
type Block struct {
	Type      string         `json:"type"`
	Text      string         `json:"text,omitempty"`
	ID        string         `json:"id,omitempty"`
	Name      string         `json:"name,omitempty"`
	Input     map[string]any `json:"input,omitempty"`
	ToolUseID string         `json:"tool_use_id,omitempty"`
	Content   any            `json:"content,omitempty"`
	IsError   bool           `json:"is_error,omitempty"`
	Images    []ImageBlob    `json:"images,omitempty"`
	// StartedAt tool_use 开始时刻（RFC3339Nano），供进行中计时。
	StartedAt string `json:"startedAt,omitempty"`
	// DurationMs tool_result 完成后写入的墙钟毫秒；HasDurationMs 区分「未写」与 0。
	DurationMs    int  `json:"durationMs,omitempty"`
	HasDurationMs bool `json:"-"`
}

// ImageBlob 是 tool_result 附带的截图。
type ImageBlob struct {
	MIME   string `json:"mime,omitempty"`
	Base64 string `json:"base64,omitempty"`
}

// Message 是 loop 内部与 snapshot 往返的 transcript 消息。
type Message struct {
	Type      string    `json:"type"`
	UUID      string    `json:"uuid,omitempty"`
	RoundID   string    `json:"roundId,omitempty"`
	Timestamp time.Time `json:"timestamp,omitempty"`
	// IsMeta 进模型上下文、界面不展示（续写提示等系统注入）。
	IsMeta  bool    `json:"isMeta,omitempty"`
	Message Payload `json:"message"`
}

// Payload 是模型 API 看到的 role/content。
type Payload struct {
	Role    string  `json:"role"`
	Content []Block `json:"content"`
}

// Usage 是一次模型调用的 token 用量。
type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

func newUserTextMessage(text string) Message {
	return newUserMessage(text, nil)
}

// newUserMessage 写入用户文本；images 非空时挂在 text block 上，供 vision 模型看见图。
func newUserMessage(text string, images []ImageBlob) Message {
	block := Block{Type: "text", Text: text}
	if len(images) > 0 {
		block.Images = make([]ImageBlob, 0, len(images))
		for _, img := range images {
			if strings.TrimSpace(img.Base64) == "" {
				continue
			}
			mime := strings.TrimSpace(img.MIME)
			if mime == "" {
				mime = "image/png"
			}
			block.Images = append(block.Images, ImageBlob{MIME: mime, Base64: img.Base64})
		}
	}
	return Message{
		Type:      "user",
		UUID:      uuid.NewString(),
		Timestamp: time.Now(),
		Message: Payload{
			Role:    "user",
			Content: []Block{block},
		},
	}
}

func newAssistantMessage(blocks []Block) Message {
	if blocks == nil {
		blocks = []Block{}
	}
	return Message{
		Type:      "assistant",
		UUID:      uuid.NewString(),
		Timestamp: time.Now(),
		Message: Payload{
			Role:    "assistant",
			Content: blocks,
		},
	}
}

func newToolResultMessage(toolUseID, content string, isError bool, images []tools.ImageBlob, durationMs int) Message {
	block := Block{
		Type:          "tool_result",
		ToolUseID:     toolUseID,
		Content:       content,
		IsError:       isError,
		DurationMs:    durationMs,
		HasDurationMs: true,
	}
	if len(images) > 0 {
		block.Images = make([]ImageBlob, 0, len(images))
		for _, img := range images {
			if strings.TrimSpace(img.Base64) == "" {
				continue
			}
			mime := strings.TrimSpace(img.MIME)
			if mime == "" {
				mime = "image/jpeg"
			}
			block.Images = append(block.Images, ImageBlob{MIME: mime, Base64: img.Base64})
		}
	}
	return Message{
		Type:      "user",
		UUID:      uuid.NewString(),
		Timestamp: time.Now(),
		Message: Payload{
			Role:    "user",
			Content: []Block{block},
		},
	}
}

func newSystemMessage(text string) Message {
	return Message{
		Type:      "system",
		UUID:      uuid.NewString(),
		Timestamp: time.Now(),
		Message: Payload{
			Role:    "user",
			Content: []Block{{Type: "text", Text: text}},
		},
	}
}

func (m Message) envelopeMap() map[string]any {
	content := make([]any, 0, len(m.Message.Content))
	for _, b := range m.Message.Content {
		content = append(content, blockMap(b))
	}
	out := map[string]any{
		"type": m.Type,
		"message": map[string]any{
			"role":    m.Message.Role,
			"content": content,
		},
	}
	if m.UUID != "" {
		out["uuid"] = m.UUID
	}
	if m.IsMeta {
		out["isMeta"] = true
	}
	if m.Type == "system" {
		if text := m.text(); text != "" {
			out["content"] = text
		}
	}
	return out
}

func blockMap(b Block) map[string]any {
	out := map[string]any{"type": b.Type}
	if b.Text != "" {
		out["text"] = b.Text
	}
	if b.ID != "" {
		out["id"] = b.ID
	}
	if b.Name != "" {
		out["name"] = b.Name
	}
	if b.Input != nil {
		out["input"] = b.Input
	}
	if b.Type == "tool_use" {
		if title := tooltitle.FromInput(b.Input); title != "" {
			out["title"] = title
		}
		if b.StartedAt != "" {
			out["startedAt"] = b.StartedAt
		}
	}
	if b.ToolUseID != "" {
		out["tool_use_id"] = b.ToolUseID
	}
	if b.Content != nil {
		out["content"] = b.Content
	}
	if b.IsError {
		out["is_error"] = true
	}
	if b.HasDurationMs {
		out["durationMs"] = b.DurationMs
	}
	if len(b.Images) > 0 {
		out["images"] = b.Images
	}
	return out
}

func messagesFromSnapshot(raw []map[string]any) []Message {
	out := make([]Message, 0, len(raw))
	for _, row := range raw {
		if row == nil {
			continue
		}
		msg := Message{Type: stringFromAny(row["type"])}
		if msg.Type == "" {
			msg.Type = "user"
		}
		msg.UUID = stringFromAny(row["uuid"])
		msg.RoundID = stringFromAny(row["roundId"])
		msg.IsMeta = boolFromAny(row["isMeta"])
		if ts := stringFromAny(row["timestamp"]); ts != "" {
			if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
				msg.Timestamp = t
			}
		}
		payload, _ := row["message"].(map[string]any)
		if payload == nil {
			payload = row
		}
		msg.Message.Role = stringFromAny(payload["role"])
		if msg.Message.Role == "" {
			if msg.Type == "assistant" {
				msg.Message.Role = "assistant"
			} else {
				msg.Message.Role = "user"
			}
		}
		msg.Message.Content = parseBlocks(payload["content"])
		if len(msg.Message.Content) == 0 {
			if text := stringFromAny(payload["content"]); text != "" {
				msg.Message.Content = []Block{{Type: "text", Text: text}}
			}
		}
		out = append(out, msg)
	}
	return out
}

func parseBlocks(raw any) []Block {
	switch v := raw.(type) {
	case string:
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return []Block{{Type: "text", Text: v}}
	case []any:
		out := make([]Block, 0, len(v))
		for _, item := range v {
			row, ok := item.(map[string]any)
			if !ok {
				continue
			}
			out = append(out, blockFromMap(row))
		}
		return out
	case []map[string]any:
		out := make([]Block, 0, len(v))
		for _, row := range v {
			out = append(out, blockFromMap(row))
		}
		return out
	default:
		return nil
	}
}

func blockFromMap(row map[string]any) Block {
	b := Block{
		Type:      stringFromAny(row["type"]),
		Text:      rawStringFromAny(row["text"]),
		ID:        stringFromAny(row["id"]),
		Name:      stringFromAny(row["name"]),
		ToolUseID: stringFromAny(row["tool_use_id"]),
		IsError:   boolFromAny(row["is_error"]),
		StartedAt: stringFromAny(row["startedAt"]),
	}
	if input, ok := row["input"].(map[string]any); ok {
		// 历史里 Cursor ACP 可能存了 MCP 信封；进上下文前拆成扁平入参。
		b.Input = tools.FlattenMCPEnvelope(input)
	}
	if c, ok := row["content"]; ok {
		b.Content = c
	}
	if _, ok := row["durationMs"]; ok {
		b.DurationMs = intFromAny(row["durationMs"])
		b.HasDurationMs = true
	}
	b.Images = parseImageBlobs(row["images"])
	return b
}

func parseImageBlobs(raw any) []ImageBlob {
	list, ok := raw.([]any)
	if !ok {
		if typed, ok := raw.([]ImageBlob); ok {
			return typed
		}
		return nil
	}
	out := make([]ImageBlob, 0, len(list))
	for _, item := range list {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		b64 := stringFromAny(row["base64"])
		if b64 == "" {
			continue
		}
		mime := stringFromAny(row["mime"])
		if mime == "" {
			mime = "image/jpeg"
		}
		out = append(out, ImageBlob{MIME: mime, Base64: b64})
	}
	return out
}

func (m Message) SummaryText() string {
	return m.text()
}

func (m Message) text() string {
	parts := make([]string, 0, len(m.Message.Content))
	for _, b := range m.Message.Content {
		if b.Type == "text" && b.Text != "" {
			parts = append(parts, b.Text)
		}
		if b.Type == "tool_result" {
			parts = append(parts, toolResultText(b))
		}
	}
	return strings.Join(parts, "\n")
}

func toolResultText(b Block) string {
	switch v := b.Content.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	default:
		if v == nil {
			return ""
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		return string(raw)
	}
}

func stringFromAny(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

// rawStringFromAny 原样取字符串（正文首尾空白是内容的一部分）。
func rawStringFromAny(v any) string {
	s, _ := v.(string)
	return s
}

func boolFromAny(v any) bool {
	b, _ := v.(bool)
	return b
}

func intFromAny(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	default:
		return 0
	}
}
