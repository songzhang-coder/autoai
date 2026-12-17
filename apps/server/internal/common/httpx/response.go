package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
)

// JSON 向客户端写出 JSON 响应，所有 API 都通过这里统一 content-type。
func JSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// ListMeta 列表响应可选分页元数据。
type ListMeta struct {
	Total    *int
	Page     *int
	PageSize *int
}

// Success 写出标准成功信封 { ok: true, data }。
func Success(w http.ResponseWriter, data any) {
	JSON(w, http.StatusOK, map[string]any{"ok": true, "data": data})
}

// Created 写出 201 创建成功信封 { ok: true, data }。
func Created(w http.ResponseWriter, data any) {
	JSON(w, http.StatusCreated, map[string]any{"ok": true, "data": data})
}

// List 写出列表成功信封 { ok: true, data, total?, page?, pageSize? }。
func List(w http.ResponseWriter, data any, meta ListMeta) {
	if data == nil {
		data = []any{}
	}
	payload := map[string]any{"ok": true, "data": data}
	if meta.Total != nil {
		payload["total"] = *meta.Total
	}
	if meta.Page != nil {
		payload["page"] = *meta.Page
	}
	if meta.PageSize != nil {
		payload["pageSize"] = *meta.PageSize
	}
	JSON(w, http.StatusOK, payload)
}

// NoContent 写出无数据成功信封 { ok: true }。
func NoContent(w http.ResponseWriter) {
	JSON(w, http.StatusOK, map[string]any{"ok": true})
}

// Error 写出错误响应，统一 error/message 字段。
func Error(w http.ResponseWriter, status int, err error) {
	if err == nil {
		err = errors.New(http.StatusText(status))
	}
	JSON(w, status, map[string]any{
		"error":   true,
		"message": err.Error(),
	})
}

// ErrorPayload 返回标准错误 map，供 WebSocket / NDJSON 等非 REST 场景复用。
func ErrorPayload(message string) map[string]any {
	return map[string]any{"error": true, "message": message}
}

// DecodeJSON 将请求体解析到目标结构，空请求体由业务层自行决定是否合法。
func DecodeJSON(r *http.Request, target any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(target)
}

// Method 判断请求方法是否属于当前 handler 支持的业务动作。
func Method(w http.ResponseWriter, r *http.Request, allowed ...string) bool {
	for _, method := range allowed {
		if r.Method == method {
			return true
		}
	}
	Error(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
	return false
}
