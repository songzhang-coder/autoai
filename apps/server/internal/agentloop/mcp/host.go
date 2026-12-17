package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ServerConfig 描述一个 MCP server。
type ServerConfig struct {
	Name string
	Type string // http | sse
	Env  map[string]string
	URL  string
	// Headers 是 HTTP/SSE 连接每个请求附带的请求头（对应 .mcp.json http_headers，值支持 ${VAR}）。
	Headers map[string]string
	// EnvHeaders 请求头名 → 环境变量名（对应 .mcp.json env_http_headers），展开时从会话 env 取值并入 Headers。
	EnvHeaders map[string]string
}

// Image 是 MCP 工具结果里的图片块（base64 编码）。
type Image struct {
	MIME   string
	Base64 string
}

// CallResult 是一次 tools/call 的结果：文本块合并为 Text，图片块进 Images，IsError 对应 MCP isError。
type CallResult struct {
	Text    string
	Images  []Image
	IsError bool
}

// Tool 是远端工具元数据。
type Tool struct {
	Server      string
	Name        string
	Description string
	InputSchema map[string]any
	ReadOnly    bool
	Call        func(ctx context.Context, input map[string]any) (CallResult, error)
}

// Host 管理一组 MCP 连接。
type Host struct {
	mu      sync.Mutex
	clients []*client
}

type client struct {
	name    string
	kind    string
	url     string
	headers map[string]string
	http    *http.Client
}

type rpcMsg struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      any            `json:"id,omitempty"`
	Method  string         `json:"method,omitempty"`
	Params  map[string]any `json:"params,omitempty"`
	Result  any            `json:"result,omitempty"`
	Error   any            `json:"error,omitempty"`
}

func (h *Host) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.clients {
		c.http.CloseIdleConnections()
	}
	h.clients = nil
}

// Connect 按配置建立连接并列出 tools。
func (h *Host) Connect(ctx context.Context, cfg ServerConfig, extraEnv map[string]string) ([]Tool, error) {
	kind := strings.ToLower(strings.TrimSpace(cfg.Type))
	if kind == "" {
		kind = "http"
	}
	cfg = ExpandConfig(cfg, extraEnv)
	switch kind {
	case "sse":
		return h.connectHTTP(ctx, cfg, true)
	case "http":
		return h.connectHTTP(ctx, cfg, false)
	default:
		return nil, fmt.Errorf("unsupported mcp type %q: %s", kind, cfg.Name)
	}
}

func (h *Host) connectHTTP(ctx context.Context, cfg ServerConfig, sse bool) ([]Tool, error) {
	if strings.TrimSpace(cfg.URL) == "" {
		return nil, errors.New("mcp url is required")
	}
	c := &client{
		name:    cfg.Name,
		kind:    "http",
		url:     cfg.URL,
		headers: cfg.Headers,
		http:    &http.Client{},
	}
	if sse {
		c.kind = "sse"
	}
	initCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if _, err := c.callHTTP(initCtx, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "autoai-agentloop", "version": "1"},
	}); err != nil {
		return nil, err
	}
	listCtx, cancelList := context.WithTimeout(ctx, 30*time.Second)
	defer cancelList()
	tools, err := c.listToolsHTTP(listCtx)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.clients = append(h.clients, c)
	h.mu.Unlock()
	return wrapToolsHTTP(cfg.Name, c, tools), nil
}

func wrapToolsHTTP(server string, c *client, raw []map[string]any) []Tool {
	out := make([]Tool, 0, len(raw))
	for _, row := range raw {
		name, _ := row["name"].(string)
		if name == "" {
			continue
		}
		desc, _ := row["description"].(string)
		schema, _ := row["inputSchema"].(map[string]any)
		toolName := name
		out = append(out, Tool{
			Server: server, Name: name, Description: desc, InputSchema: schema,
			ReadOnly: mcpReadOnlyHint(row),
			Call: func(ctx context.Context, input map[string]any) (CallResult, error) {
				res, err := c.callHTTP(ctx, "tools/call", map[string]any{"name": toolName, "arguments": input})
				if err != nil {
					return CallResult{}, err
				}
				return parseCallResult(res), nil
			},
		})
	}
	return out
}

func (c *client) listToolsHTTP(ctx context.Context) ([]map[string]any, error) {
	res, err := c.callHTTP(ctx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	return parseToolList(res), nil
}

func mcpReadOnlyHint(row map[string]any) bool {
	ann, _ := row["annotations"].(map[string]any)
	if ann == nil {
		return false
	}
	v, _ := ann["readOnlyHint"].(bool)
	return v
}

func parseToolList(res any) []map[string]any {
	root, _ := res.(map[string]any)
	if root == nil {
		return nil
	}
	raw, _ := root["tools"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		row, ok := item.(map[string]any)
		if ok {
			out = append(out, row)
		}
	}
	return out
}

// parseCallResult 解析 MCP tools/call 结果：text 块按行合并，image 块保留为图片，isError 透传；
// 没有任何 text/image 块时把整个结果 JSON 作为文本返回给模型。
func parseCallResult(res any) CallResult {
	root, _ := res.(map[string]any)
	if root == nil {
		b, _ := json.Marshal(res)
		return CallResult{Text: string(b)}
	}
	out := CallResult{}
	out.IsError, _ = root["isError"].(bool)
	var parts []string
	if content, ok := root["content"].([]any); ok {
		for _, item := range content {
			row, _ := item.(map[string]any)
			if row == nil {
				continue
			}
			switch row["type"] {
			case "image":
				data, _ := row["data"].(string)
				mime, _ := row["mimeType"].(string)
				if data != "" {
					out.Images = append(out.Images, Image{MIME: mime, Base64: data})
				}
			default:
				if t, _ := row["text"].(string); t != "" {
					parts = append(parts, t)
				}
			}
		}
	}
	out.Text = strings.Join(parts, "\n")
	if out.Text == "" && len(out.Images) == 0 {
		b, _ := json.Marshal(root)
		out.Text = string(b)
	}
	return out
}

func (c *client) callHTTP(ctx context.Context, method string, params map[string]any) (any, error) {
	id := uuid.NewString()
	msg := rpcMsg{JSONRPC: "2.0", ID: id, Method: method, Params: params}
	raw, _ := json.Marshal(msg)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	if c.kind == "sse" {
		req.Header.Set("Accept", "text/event-stream, application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	var parsed rpcMsg
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("mcp http: %s", strings.TrimSpace(string(body)))
	}
	if parsed.Error != nil {
		return nil, fmt.Errorf("mcp error: %v", parsed.Error)
	}
	return parsed.Result, nil
}
