SET search_path TO agent;

-- 网页/客户端登录态：网关重启后仍可凭 ws_auth 恢复，设备登记不丢。
CREATE TABLE IF NOT EXISTS web_sessions (
	token TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	provider TEXT NOT NULL DEFAULT '',
	expires_at TIMESTAMPTZ NOT NULL,
	created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_web_sessions_expires ON web_sessions (expires_at);
