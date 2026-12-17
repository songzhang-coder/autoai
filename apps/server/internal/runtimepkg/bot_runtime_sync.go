package runtimepkg

import (
	"context"

	"autoai/agent/internal/common/app"
)

// notifyBotRuntime 已装插件或模型目录变了，让常驻本尊重解析一次。
func notifyBotRuntime(rt app.RuntimeManager, ctx context.Context, user, botID string) {
	if rt == nil {
		return
	}
	syncer, ok := rt.(app.BotRuntimeSyncer)
	if !ok || syncer == nil {
		return
	}
	syncer.SyncBotRuntime(ctx, user, botID)
}
