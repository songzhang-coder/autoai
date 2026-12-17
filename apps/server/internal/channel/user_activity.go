package channel

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"autoai/agent/internal/common/app"
)

// countsAsUserActivity 判断一次入口是否算用户活动（用于云桌面空闲回收）。
// 算：人工消息、渠道入站、外部 wake。
// 不算：定时（scheduled，bot 自动 wake 与任务回报）、dream、resume（网关重启续跑）。
func countsAsUserActivity(req app.PromptEnqueueRequest) bool {
	switch strings.TrimSpace(req.ChannelType) {
	case "scheduled", "resume":
		return false
	}
	switch strings.TrimSpace(req.Beat) {
	case "dream", "resume":
		return false
	}
	return true
}

// recordUserActivity 在入口处刷新用户最近活动时间；失败只记日志，不影响本轮执行。
func (m *Manager) recordUserActivity(ctx context.Context, req app.PromptEnqueueRequest) {
	if m.store == nil || !countsAsUserActivity(req) {
		return
	}
	if err := m.store.TouchUserActive(ctx, req.UserID, time.Now()); err != nil {
		slog.Warn("record user activity", "user", req.UserID, "err", err)
	}
}
