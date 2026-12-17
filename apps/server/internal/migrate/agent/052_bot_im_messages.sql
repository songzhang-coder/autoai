SET search_path TO agent;

-- 助手 IM 独立消息表：展示只查这张表，末尾分页，不扫 session_events。
CREATE TABLE IF NOT EXISTS bot_im_messages (
	id TEXT PRIMARY KEY,
	session_id TEXT NOT NULL,
	bot_id TEXT NOT NULL DEFAULT '',
	role TEXT NOT NULL,
	msg_type TEXT NOT NULL,
	text TEXT NOT NULL DEFAULT '',
	media_json JSONB NOT NULL DEFAULT '{}',
	meta_json JSONB NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_bot_im_messages_session_created
	ON bot_im_messages (session_id, created_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_bot_im_messages_bot_created
	ON bot_im_messages (bot_id, created_at DESC, id DESC);

-- 某会话是否已从 session_events 一次性灌进 IM 表。
CREATE TABLE IF NOT EXISTS bot_im_sync (
	session_id TEXT PRIMARY KEY,
	synced_at TEXT NOT NULL
);
