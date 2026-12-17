package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"autoai/agent/internal/common/wsx"
)

// PluginCallRecord 是会话里一次绑定页签的插件工具调用：start 与 result 两条 plugin.call 事件合并而成。
type PluginCallRecord struct {
	CallID    string         `json:"callId"`
	ToolUseID string         `json:"toolUseId,omitempty"`
	Plugin    string         `json:"plugin"`
	Action    string         `json:"action"`
	View      string         `json:"view"`
	Status    string         `json:"status"`
	Input     map[string]any `json:"input,omitempty"`
	Output    map[string]any `json:"output,omitempty"`
	Error     string         `json:"error,omitempty"`
	StartedAt string         `json:"startedAt"`
	EndedAt   string         `json:"endedAt,omitempty"`
}

// ListPluginCalls 按发生顺序列出会话里某插件的工具调用；没有 result 的调用状态为 running。
func (s *Store) ListPluginCalls(ctx context.Context, sessionID, plugin string) ([]PluginCallRecord, error) {
	sessionID = strings.TrimSpace(sessionID)
	plugin = strings.TrimSpace(plugin)
	if sessionID == "" || plugin == "" {
		return nil, errors.New("sessionId and plugin are required")
	}
	return s.pluginCalls(ctx, `SELECT payload_json FROM session_events
		WHERE session_id = $1 AND event_type = 'plugin.call'
		  AND payload_json::jsonb -> 'data' ->> 'plugin' = $2
		ORDER BY created_at ASC, id ASC`, sessionID, plugin)
}

// GetPluginCall 取会话里的一次插件调用；不存在时返回 nil。
func (s *Store) GetPluginCall(ctx context.Context, sessionID, callID string) (*PluginCallRecord, error) {
	sessionID = strings.TrimSpace(sessionID)
	callID = strings.TrimSpace(callID)
	if sessionID == "" || callID == "" {
		return nil, errors.New("sessionId and callId are required")
	}
	calls, err := s.pluginCalls(ctx, `SELECT payload_json FROM session_events
		WHERE session_id = $1 AND event_type = 'plugin.call'
		  AND payload_json::jsonb -> 'data' ->> 'callId' = $2
		ORDER BY created_at ASC, id ASC`, sessionID, callID)
	if err != nil || len(calls) == 0 {
		return nil, err
	}
	return &calls[0], nil
}

// pluginCalls 把查到的 plugin.call 事件按 callId 合并成调用记录。
func (s *Store) pluginCalls(ctx context.Context, query string, args ...any) ([]PluginCallRecord, error) {
	rows, err := s.query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PluginCallRecord{}
	index := map[string]int{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var env wsx.Envelope
		if err := json.Unmarshal([]byte(raw), &env); err != nil {
			return nil, err
		}
		data, _ := env.Data.(map[string]any)
		callID := stringFromAny(data["callId"])
		if callID == "" {
			continue
		}
		ts := env.Timestamp.UTC().Format(time.RFC3339Nano)
		switch stringFromAny(data["phase"]) {
		case "start":
			index[callID] = len(out)
			input, _ := data["input"].(map[string]any)
			out = append(out, PluginCallRecord{
				CallID:    callID,
				ToolUseID: stringFromAny(data["toolUseId"]),
				Plugin:    stringFromAny(data["plugin"]),
				Action:    stringFromAny(data["action"]),
				View:      stringFromAny(data["view"]),
				Status:    "running",
				Input:     input,
				StartedAt: ts,
			})
		case "result":
			i, ok := index[callID]
			if !ok {
				continue
			}
			rec := &out[i]
			rec.Output, _ = data["output"].(map[string]any)
			rec.Error = stringFromAny(data["error"])
			rec.EndedAt = ts
			rec.Status = "done"
			if rec.Error != "" {
				rec.Status = "error"
			}
		}
	}
	return out, rows.Err()
}
