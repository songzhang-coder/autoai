package channel

import (
	"context"
	"strings"

	"autoai/agent/internal/kernel"
)

// platformEnv 平台为会话进程提供的键：终端回调 origin、本机回环 origin、会话与用户标识。
// AUTOAI_HTTP_ORIGIN 读安装配置（GuestHTTPOrigin）；AUTOAI_LOOPBACK_HTTP_ORIGIN 仅本机 agentloop host MCP 用。
// 有 sessions.bot_id 时带上助手 MEMORY.md 路径（按绑定终端 WorkspaceRoot 拼绝对路径）；正文由工作空间 desk 读写。
func (m *Manager) platformEnv(userID, sessionID, workspaceRoot string) map[string]string {
	env := map[string]string{
		"AUTOAI_HTTP_ORIGIN":          m.config.GuestHTTPOrigin(),
		"AUTOAI_LOOPBACK_HTTP_ORIGIN": m.config.LoopbackHTTPOrigin(),
	}
	if sid := strings.TrimSpace(sessionID); sid != "" {
		env["AUTOAI_SESSION_ID"] = sid
	}
	if uid := strings.TrimSpace(userID); uid != "" {
		env["AUTOAI_USER_ID"] = uid
		env["WS_USER_ID"] = uid
	}
	if m.store != nil {
		if botID, err := m.store.SessionBotID(context.Background(), userID, sessionID); err == nil && botID != "" {
			if path := kernel.MemoryPath(workspaceRoot, botID); path != "" {
				env[kernel.KeyMemory] = path
			}
		}
	}
	return env
}
