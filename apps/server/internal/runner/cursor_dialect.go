package runner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// cursorDialect Cursor CLI（agent acp）方言：扩展方法、权限自动 allow、ask 挂起。
type cursorDialect struct {
	model string
	mode  string
	mu    sync.Mutex
	asks  map[string]*cursorAskPending
}

func newCursorDialect(model, mode string) *cursorDialect {
	return &cursorDialect{
		model: strings.TrimSpace(model),
		// 保留原始 mode（含 agent），握手时有值才 set_mode，避免 resume 残留旧模式。
		mode: strings.ToLower(strings.TrimSpace(mode)),
		asks: map[string]*cursorAskPending{},
	}
}

// CancelPendingAsks 业务逻辑：中断/关闭时收口挂起请求，避免 Cursor 永久等待。
// ask → cancelled；plan（create_plan）→ rejected（官方形状，勿用 cancelled）。
func (d *cursorDialect) CancelPendingAsks(p *Process) {
	if d == nil || p == nil {
		return
	}
	d.mu.Lock()
	pending := make([]*cursorAskPending, 0, len(d.asks))
	seen := map[*cursorAskPending]struct{}{}
	for _, ask := range d.asks {
		if ask == nil {
			continue
		}
		if _, ok := seen[ask]; ok {
			continue
		}
		seen[ask] = struct{}{}
		pending = append(pending, ask)
	}
	d.asks = map[string]*cursorAskPending{}
	d.mu.Unlock()
	for _, ask := range pending {
		outcome := "cancelled"
		if ask.Kind == "plan" {
			outcome = "rejected"
		}
		_ = p.writeFrame(map[string]any{
			"jsonrpc": "2.0",
			"id":      ask.AcpID,
			"result": map[string]any{
				"outcome": map[string]any{
					"outcome": outcome,
				},
			},
		})
	}
}

// ReplayPendingPermissions 业务逻辑：把仍挂起的 ask/plan 再推一次 permission.request，
// 供浏览器重连/切回会话后恢复表单或 Build，避免内存队列丢失后会话死锁。
func (d *cursorDialect) ReplayPendingPermissions(onEvent func(Event) error) {
	if d == nil || onEvent == nil {
		return
	}
	d.mu.Lock()
	pending := make([]*cursorAskPending, 0, len(d.asks))
	seen := map[*cursorAskPending]struct{}{}
	for _, ask := range d.asks {
		if ask == nil || len(ask.Flat) == 0 {
			continue
		}
		if _, ok := seen[ask]; ok {
			continue
		}
		seen[ask] = struct{}{}
		pending = append(pending, ask)
	}
	d.mu.Unlock()
	for _, ask := range pending {
		data := map[string]any{}
		for k, v := range ask.Flat {
			data[k] = v
		}
		_ = onEvent(Event{
			RequestID: jsonIDString(ask.AcpID),
			Type:      "permission.request",
			Data:      data,
		})
	}
}

func (d *cursorDialect) Initialize(ctx context.Context, p *Process, req Request) error {
	return p.initializeCursorACP(ctx, req, d.model, d.mode)
}

// normalizeCursorModeID 归一化 Cursor 模式 id；空、agent、plan、architect 表示默认，不强制 set_mode。
func normalizeCursorModeID(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ask":
		return "ask"
	case "agent", "plan", "architect", "":
		return ""
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

// HandleAgentMethod 业务逻辑：permission 自动批准；ask_question / create_plan 挂起；其余 cursor/* MVP 应答。
func (d *cursorDialect) HandleAgentMethod(
	p *Process,
	method string,
	msg map[string]any,
	params map[string]any,
	onEvent func(Event) error,
) ([]Event, error) {
	if method == "session/request_permission" {
		return d.autoAllowPermission(p, msg, params)
	}
	if strings.HasPrefix(method, "cursor/") {
		return d.handleCursorExtension(p, method, msg, params, onEvent)
	}
	if msg["id"] != nil {
		_ = p.writeFrame(map[string]any{
			"jsonrpc": "2.0",
			"id":      msg["id"],
			"error": map[string]any{
				"code":    -32601,
				"message": "Method not found: " + method,
			},
		})
	}
	return nil, nil
}

// SendPermissionResponse 业务逻辑：ask/create_plan 回官方 outcome；否则回落标准 permission。
// Build 批准 plan 时先 fire-and-forget session/set_mode=agent，再回 accepted，
// 避免 Cursor 仍停在 plan 模式直接 end_turn（表现为「点了 Build 没生效」）。
func (d *cursorDialect) SendPermissionResponse(p *Process, params map[string]any) error {
	requestID, _ := params["requestId"].(string)
	requestID = strings.TrimSpace(requestID)
	acpRequestID := jsonIDString(params["acpRequestId"])
	if requestID == "" && acpRequestID == "" {
		return errors.New("permission response missing requestId")
	}
	behavior, _ := params["behavior"].(string)
	if ask, ok := d.takeAsk(requestID, acpRequestID); ok {
		var result map[string]any
		if ask.Kind == "plan" {
			if strings.TrimSpace(behavior) == "allow" {
				_ = p.writeCursorSetModeFireAndForget("agent")
			}
			result = buildCursorCreatePlanResult(behavior, params, ask)
		} else {
			result = buildCursorAskQuestionResult(ask.Params, behavior, params["updatedInput"])
		}
		return p.writeFrame(map[string]any{
			"jsonrpc": "2.0",
			"id":      ask.AcpID,
			"result":  result,
		})
	}
	return sendStandardPermissionResponse(p, params)
}

// autoAllowPermission Cursor 工具权限不弹前端，直接 selected。
func (d *cursorDialect) autoAllowPermission(
	p *Process,
	msg map[string]any,
	params map[string]any,
) ([]Event, error) {
	businessID := permissionBusinessRequestID(params)
	if businessID == "" {
		businessID = jsonIDString(msg["id"])
	}
	if businessID != "" {
		p.rememberPermissionRequest(businessID, msg["id"])
	}
	if msg["id"] == nil {
		return nil, nil
	}
	optionID := pickPermissionAllowOptionID(params)
	_ = p.writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"id":      msg["id"],
		"result": map[string]any{
			"outcome": map[string]any{
				"outcome":  "selected",
				"optionId": optionID,
			},
		},
	})
	if businessID != "" {
		p.forgetPermissionRequest(businessID)
	}
	return nil, nil
}

// handleCursorExtension 处理 cursor/* 扩展方法。
func (d *cursorDialect) handleCursorExtension(
	p *Process,
	method string,
	msg map[string]any,
	params map[string]any,
	onEvent func(Event) error,
) ([]Event, error) {
	if method == "cursor/ask_question" {
		return d.handleAskQuestion(p, msg, params, onEvent)
	}
	if method == "cursor/create_plan" {
		return d.handleCreatePlan(p, msg, params, onEvent)
	}
	event := Event{
		RequestID: jsonIDString(msg["id"]),
		Type:      "cursor.extension",
		Data: map[string]any{
			"method": method,
			"params": params,
			"id":     msg["id"],
		},
	}
	if onEvent != nil {
		if err := onEvent(event); err != nil {
			return []Event{event}, err
		}
	}
	if msg["id"] != nil {
		_ = p.writeFrame(map[string]any{
			"jsonrpc": "2.0",
			"id":      msg["id"],
			"error": map[string]any{
				"code":    -32601,
				"message": "Method not found: " + method,
			},
		})
	}
	return []Event{event}, nil
}

// handleAskQuestion 挂起并发出 question.request，由网关作为 question 事件请求交给订阅插件的表单作答。
// 表单的待答状态由插件调用记录承载，这里不登记 permission 重放。
func (d *cursorDialect) handleAskQuestion(
	p *Process,
	msg map[string]any,
	params map[string]any,
	onEvent func(Event) error,
) ([]Event, error) {
	if msg["id"] == nil {
		return nil, nil
	}
	question := normalizeCursorAskQuestion(params)
	businessID, _ := question["requestId"].(string)
	if acpID := jsonIDString(msg["id"]); acpID != "" {
		question["acpRequestId"] = acpID
	}
	d.rememberAsk(businessID, msg["id"], params, "ask", nil)
	event := Event{
		RequestID: jsonIDString(msg["id"]),
		Type:      "question.request",
		Data:      question,
	}
	if onEvent != nil {
		if err := onEvent(event); err != nil {
			return []Event{event}, err
		}
	}
	return []Event{event}, nil
}

// handleCreatePlan 挂起并归一化为 CreatePlan permission.request。
func (d *cursorDialect) handleCreatePlan(
	p *Process,
	msg map[string]any,
	params map[string]any,
	onEvent func(Event) error,
) ([]Event, error) {
	if msg["id"] == nil {
		return nil, nil
	}
	flat := normalizeCursorCreatePlanToPermission(p, params)
	businessID, _ := flat["requestId"].(string)
	if acpID := jsonIDString(msg["id"]); acpID != "" {
		flat["acpRequestId"] = acpID
	}
	d.rememberAsk(businessID, msg["id"], params, "plan", flat)
	event := Event{
		RequestID: jsonIDString(msg["id"]),
		Type:      "permission.request",
		Data:      flat,
	}
	if onEvent != nil {
		if err := onEvent(event); err != nil {
			return []Event{event}, err
		}
	}
	return []Event{event}, nil
}

func (d *cursorDialect) rememberAsk(businessRequestID string, acpID any, params map[string]any, kind string, flat map[string]any) {
	businessRequestID = strings.TrimSpace(businessRequestID)
	if d == nil || businessRequestID == "" || acpID == nil {
		return
	}
	kind = strings.TrimSpace(kind)
	if kind == "" {
		kind = "ask"
	}
	flatCopy := map[string]any{}
	for k, v := range flat {
		flatCopy[k] = v
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.asks == nil {
		d.asks = map[string]*cursorAskPending{}
	}
	pending := &cursorAskPending{AcpID: acpID, Params: params, Kind: kind, Flat: flatCopy}
	d.asks[businessRequestID] = pending
	if acpKey := jsonIDString(acpID); acpKey != "" && acpKey != businessRequestID {
		d.asks[acpKey] = pending
	}
}

func (d *cursorDialect) takeAsk(requestID, acpRequestID string) (*cursorAskPending, bool) {
	if d == nil {
		return nil, false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.asks == nil {
		return nil, false
	}
	var ask *cursorAskPending
	var key string
	if requestID != "" {
		if got, ok := d.asks[requestID]; ok {
			ask = got
			key = requestID
		}
	}
	if ask == nil && acpRequestID != "" {
		if got, ok := d.asks[acpRequestID]; ok {
			ask = got
			key = acpRequestID
		}
	}
	if ask == nil {
		return nil, false
	}
	delete(d.asks, key)
	for k, v := range d.asks {
		if v == ask {
			delete(d.asks, k)
		}
	}
	return ask, true
}

// sendStandardPermissionResponse 标准 ACP permission 回执（非 ask 请求回落）。
func sendStandardPermissionResponse(p *Process, params map[string]any) error {
	requestID, _ := params["requestId"].(string)
	requestID = strings.TrimSpace(requestID)
	acpRequestID, _ := params["acpRequestId"].(string)
	acpRequestID = strings.TrimSpace(acpRequestID)
	if requestID == "" && acpRequestID == "" {
		return errors.New("permission response missing requestId")
	}
	behavior, _ := params["behavior"].(string)
	p.permMu.Lock()
	acpID, ok := p.pendingPermissions[requestID]
	if !ok && acpRequestID != "" {
		acpID, ok = p.pendingPermissions[acpRequestID]
		if ok {
			delete(p.pendingPermissions, acpRequestID)
		}
	}
	if ok {
		delete(p.pendingPermissions, requestID)
	}
	p.permMu.Unlock()
	if !ok {
		if acpRequestID != "" {
			acpID = acpRequestID
		} else if requestID != "" {
			acpID = requestID
		} else {
			return fmt.Errorf("permission response: unknown requestId %s", requestID)
		}
	}
	optionID := "reject-once"
	if behavior == "allow" {
		optionID = "allow-once"
	}
	result := map[string]any{
		"outcome": map[string]any{
			"outcome":  "selected",
			"optionId": optionID,
		},
		"_meta": map[string]any{
			"autoai": map[string]any{
				"requestId": requestID,
				"behavior":  behavior,
			},
		},
	}
	if updated, ok := params["updatedInput"]; ok {
		result["_meta"].(map[string]any)["autoai"].(map[string]any)["updatedInput"] = updated
	}
	if message, ok := params["message"].(string); ok && strings.TrimSpace(message) != "" {
		result["_meta"].(map[string]any)["autoai"].(map[string]any)["message"] = message
	}
	return p.writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"id":      acpID,
		"result":  result,
	})
}
