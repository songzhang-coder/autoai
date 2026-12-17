SET search_path TO agent;

-- 会话 wake 调度：到点由平台 EnqueuePrompt；业务语义在插件。

CREATE TABLE IF NOT EXISTS session_wakes (
	session_id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	next_wake_at TEXT NOT NULL DEFAULT '',
	wake_reason TEXT NOT NULL DEFAULT '',
	plugin TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'active',
	prompt_text TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_session_wakes_due ON session_wakes (status, next_wake_at);
CREATE INDEX IF NOT EXISTS idx_session_wakes_user ON session_wakes (user_id);
