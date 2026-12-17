package desktop

import (
	"context"
	"strings"
)

type progressKey struct{}

// ProgressFunc 向当前回合 UI 上报一行可读进度（例如「安装插件 foo」）。
type ProgressFunc func(detail string)

// WithProgress 把进度回调挂到 ctx；Ensure / Provision / Cursor 安装沿同一 ctx 上报。
func WithProgress(ctx context.Context, fn ProgressFunc) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, progressKey{}, fn)
}

// ReportProgress 若 ctx 带了进度回调则推送 detail。
func ReportProgress(ctx context.Context, detail string) {
	detail = strings.TrimSpace(detail)
	if detail == "" {
		return
	}
	fn, _ := ctx.Value(progressKey{}).(ProgressFunc)
	if fn != nil {
		fn(detail)
	}
}
