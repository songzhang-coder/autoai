SET search_path TO agent;

-- 用户最近一次活动时间：人工消息、渠道入站、外部 wake 才记；定时、自动 wake、dream、resume 不记。
-- 云桌面空闲回收按它判断（AUTOAI_DESKTOP_IDLE_STOP_HOURS）。

CREATE TABLE IF NOT EXISTS user_activity (
	user_id TEXT PRIMARY KEY,
	last_user_active_at TEXT NOT NULL
);

-- 回填：各用户非 Bot 主会话的最近更新时间，避免部署后立刻误停。
INSERT INTO user_activity (user_id, last_user_active_at)
SELECT owner_user_id, MAX(updated_at)
FROM sessions
WHERE owner_user_id <> '' AND bot_id = ''
GROUP BY owner_user_id
ON CONFLICT (user_id) DO NOTHING;
