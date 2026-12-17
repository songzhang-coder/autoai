package runner

import (
	"context"
	"errors"
)

// ErrSteerInactive 当前没有进行中的 session/prompt，纠正无法写入。
var ErrSteerInactive = errors.New("no active turn to steer")

// BackendKind 标识会话执行基座。
type BackendKind string

const (
	// BackendAgentLoop 非 Cursor：进程内 Go AgentLoop。
	BackendAgentLoop BackendKind = "agentloop"
	// BackendCursorACP 外部 Cursor CLI（agent acp）。
	BackendCursorACP BackendKind = "cursor-acp"
)

// Backend 是 Go gateway 对接的会话执行后端抽象。
type Backend interface {
	Kind() BackendKind
	CallStream(ctx context.Context, req Request, onEvent func(Event) error) ([]Event, error)
	Notify(method string, params map[string]any) error
	SendPermissionResponse(params map[string]any) error
	// ReplayPendingPermissions 重放仍挂起的 CreatePlan/Ask 权限请求（Cursor；AgentLoop noop）。
	ReplayPendingPermissions(onEvent func(Event) error)
	// SetSessionMode 切换会话模式（Cursor：非阻塞写 session/set_mode；AgentLoop：无操作，靠 env 热更）。
	SetSessionMode(ctx context.Context, modeID string) error
	// SteerPrompt 在进行中的 session/prompt 上再写一帧纠正；无进行中的 prompt 返回 ErrSteerInactive。
	SteerPrompt(text string) error
	Close() error
	IsAlive() bool
	SetOnExit(fn func(error))
	SetLogContext(sessionID, userID, agentsRoot string)
}
