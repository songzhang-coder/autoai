SET search_path TO agent;

-- 会话存储：按 会话 + 插件 + key 存一份 JSON，供插件工具与页面读写会话级数据（如待办列表）。
CREATE TABLE IF NOT EXISTS session_storage (
	session_id TEXT NOT NULL,
	owner_user_id TEXT NOT NULL,
	plugin TEXT NOT NULL,
	key TEXT NOT NULL,
	value_json JSONB NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (session_id, plugin, key)
);
