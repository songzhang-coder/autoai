package app

// EventRequest 一次事件发出：Mode 取 notify / request。
// Choose 为 true 时（界面发起）请求有多个候选订阅者则只返回候选，由发送方让用户选定后带 Plugin、Action 再发。
type EventRequest struct {
	Event   string         `json:"event"`
	Payload map[string]any `json:"payload,omitempty"`
	Mode    string         `json:"mode"`
	Choose  bool           `json:"choose,omitempty"`
	Plugin  string         `json:"plugin,omitempty"`
	Action  string         `json:"action,omitempty"`
	// ToolUseID 关联触发本次事件的工具调用，订阅者的页签据此挂到对应工具卡片。
	ToolUseID string `json:"toolUseId,omitempty"`
}

// EventSubscriber 候选订阅者。
type EventSubscriber struct {
	Plugin string `json:"plugin"`
	Action string `json:"action"`
	Title  string `json:"title,omitempty"`
}

// EventResult 事件结果：请求返回订阅者的结果（或待选候选），通知返回投递数；无订阅者时 NoSubscriber 为 true。
type EventResult struct {
	Result       map[string]any    `json:"result,omitempty"`
	Candidates   []EventSubscriber `json:"candidates,omitempty"`
	Delivered    int               `json:"delivered"`
	NoSubscriber bool              `json:"noSubscriber,omitempty"`
}
