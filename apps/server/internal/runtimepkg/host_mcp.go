package runtimepkg

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"autoai/agent/internal/access"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/httpx"
)

type mcpRPC struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      any            `json:"id,omitempty"`
	Method  string         `json:"method,omitempty"`
	Params  map[string]any `json:"params,omitempty"`
	Result  any            `json:"result,omitempty"`
	Error   any            `json:"error,omitempty"`
}

// handleHostMCP 平台 MCP 的 HTTP 入口（请求-响应式 JSON-RPC），server 决定提供哪一组平台工具。
func (m *Module) handleHostMCP(w http.ResponseWriter, r *http.Request, server app.PlatformMCP) {
	switch r.Method {
	case http.MethodPost:
	case http.MethodGet, http.MethodDelete:
		// Cursor Streamable HTTP：GET 开 SSE 长连。本服务是请求-响应，明确 405，客户端会跳过。
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	kinds := []access.Kind{access.Runner}
	if server == app.PlatformMCPComputer {
		kinds = []access.Kind{access.Web, access.Runner}
	}
	p, ok := access.Require(m.ctx, w, r, kinds...)
	if !ok {
		return
	}
	sessionID := strings.TrimSpace(p.SessionID)
	if sessionID == "" {
		sessionID = access.RequestSessionID(r)
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeMCP(w, r, sessionID, "", mcpRPCError(nil, -32700, "failed to read body"))
		return
	}
	body = bytesTrimSpace(body)
	if len(body) == 0 {
		writeMCP(w, r, sessionID, "", mcpRPCError(nil, -32700, "empty body"))
		return
	}
	var msg mcpRPC
	if err := json.Unmarshal(body, &msg); err != nil {
		writeMCP(w, r, sessionID, "", mcpRPCError(nil, -32700, "parse error"))
		return
	}
	if strings.TrimSpace(msg.JSONRPC) == "" {
		msg.JSONRPC = "2.0"
	}
	proto := mcpProtocolVersion(r, msg.Params)
	if strings.TrimSpace(msg.Method) == "" {
		if msg.ID == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeMCP(w, r, sessionID, proto, mcpRPCError(msg.ID, -32600, "invalid request"))
		return
	}
	if msg.ID == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	started := time.Now()
	result, rpcErr := m.dispatchHostMCP(r, sessionID, server, msg.Method, msg.Params)
	if rpcErr != nil {
		slog.Warn("host mcp", "method", msg.Method, "session", sessionID, "err", rpcErr.Error(), "ms", time.Since(started).Milliseconds())
		writeMCP(w, r, sessionID, proto, mcpRPCError(msg.ID, -32603, rpcErr.Error()))
		return
	}
	slog.Info("host mcp", "method", msg.Method, "session", sessionID, "ms", time.Since(started).Milliseconds())
	writeMCP(w, r, sessionID, proto, mcpRPC{JSONRPC: "2.0", ID: msg.ID, Result: result})
}

func (m *Module) dispatchHostMCP(r *http.Request, sessionID string, server app.PlatformMCP, method string, params map[string]any) (any, error) {
	switch strings.TrimSpace(method) {
	case "initialize":
		ver := mcpNegotiateVersion("")
		if params != nil {
			if v, _ := params["protocolVersion"].(string); strings.TrimSpace(v) != "" {
				ver = mcpNegotiateVersion(v)
			}
		}
		return map[string]any{
			"protocolVersion": ver,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"listChanged": false},
				"prompts":   map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{"name": "autoai-" + string(server), "version": "1.0.0"},
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "resources/list":
		return map[string]any{"resources": []any{}}, nil
	case "prompts/list":
		return map[string]any{"prompts": []any{}}, nil
	case "tools/list":
		if m.ctx == nil || m.ctx.Runtime == nil {
			return nil, errors.New("runtime is not configured")
		}
		list, err := m.ctx.Runtime.ListHostTools(r.Context(), sessionID, server)
		if err != nil {
			return nil, err
		}
		tools := make([]map[string]any, 0, len(list))
		names := make([]string, 0, len(list))
		for _, t := range list {
			schema := t.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object"}
			}
			row := map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"inputSchema": schema,
			}
			if t.ReadOnly {
				row["annotations"] = map[string]any{"readOnlyHint": true}
			}
			tools = append(tools, row)
			names = append(names, t.Name)
		}
		slog.Info("host mcp tools/list", "server", server, "session", sessionID, "n", len(names), "tools", names)
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		if m.ctx == nil || m.ctx.Runtime == nil {
			return nil, errors.New("runtime is not configured")
		}
		name, _ := params["name"].(string)
		input, _ := params["arguments"].(map[string]any)
		slog.Info("host mcp tools/call", "server", server, "session", sessionID, "tool", strings.TrimSpace(name))
		res, err := m.ctx.Runtime.CallHostTool(r.Context(), sessionID, server, name, input)
		if err != nil {
			return nil, err
		}
		content := []map[string]any{}
		if strings.TrimSpace(res.Content) != "" {
			content = append(content, map[string]any{"type": "text", "text": res.Content})
		}
		for _, img := range res.Images {
			mime := strings.TrimSpace(img.MIME)
			if mime == "" {
				mime = "image/jpeg"
			}
			content = append(content, map[string]any{
				"type":     "image",
				"data":     img.Base64,
				"mimeType": mime,
			})
		}
		if len(content) == 0 {
			content = append(content, map[string]any{"type": "text", "text": "{}"})
		}
		return map[string]any{"content": content, "isError": res.IsError}, nil
	default:
		return nil, errors.New("Method not found: " + method)
	}
}

func writeMCP(w http.ResponseWriter, r *http.Request, sessionID, proto string, payload any) {
	if proto == "" {
		proto = mcpProtocolVersion(r, nil)
	}
	if sessionID != "" {
		w.Header().Set("Mcp-Session-Id", sessionID)
	}
	if proto != "" {
		w.Header().Set("Mcp-Protocol-Version", proto)
	}
	// Cursor Streamable HTTP 的 Accept 同时带 json 与 event-stream。
	// 若回 SSE，客户端会走 _handleSseStream，单次 tools/call 容易收不齐响应。
	if mcpPreferJSON(r.Header.Get("Accept")) {
		httpx.JSON(w, http.StatusOK, payload)
		return
	}
	raw, _ := json.Marshal(payload)
	w.Header().Set("content-type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("event: message\ndata: "))
	_, _ = w.Write(raw)
	_, _ = w.Write([]byte("\n\n"))
}

func mcpPreferJSON(accept string) bool {
	a := strings.ToLower(accept)
	if strings.Contains(a, "application/json") || strings.TrimSpace(a) == "" {
		return true
	}
	return !strings.Contains(a, "text/event-stream")
}

func mcpProtocolVersion(r *http.Request, params map[string]any) string {
	if params != nil {
		if v, _ := params["protocolVersion"].(string); strings.TrimSpace(v) != "" {
			return mcpNegotiateVersion(v)
		}
	}
	if r != nil {
		if v := strings.TrimSpace(r.Header.Get("Mcp-Protocol-Version")); v != "" {
			return mcpNegotiateVersion(v)
		}
	}
	return mcpNegotiateVersion("")
}

func mcpNegotiateVersion(requested string) string {
	switch strings.TrimSpace(requested) {
	case "2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05":
		return strings.TrimSpace(requested)
	default:
		return "2025-03-26"
	}
}

func mcpRPCError(id any, code int, message string) map[string]any {
	return map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": message},
	}
}

func bytesTrimSpace(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}
