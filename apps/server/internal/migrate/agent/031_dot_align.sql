SET search_path TO agent;

-- Dot 对齐：活动流、治理字段、工作区类型、后台工作会话。

CREATE TABLE IF NOT EXISTS dot_activity (
	id TEXT PRIMARY KEY,
	dot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
	kind TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '',
	payload_json TEXT NOT NULL DEFAULT '{}',
	session_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_dot_activity_dot_created ON dot_activity (dot_id, created_at DESC);

ALTER TABLE bots ADD COLUMN IF NOT EXISTS rules_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE bots ADD COLUMN IF NOT EXISTS permit_mode TEXT NOT NULL DEFAULT 'ask';
ALTER TABLE bots ADD COLUMN IF NOT EXISTS workspace_kind TEXT NOT NULL DEFAULT 'platform';

CREATE TABLE IF NOT EXISTS dot_work_sessions (
	id TEXT PRIMARY KEY,
	dot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
	session_id TEXT NOT NULL,
	created_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_dot_work_sessions_session ON dot_work_sessions (session_id);
CREATE INDEX IF NOT EXISTS idx_dot_work_sessions_dot ON dot_work_sessions (dot_id, created_at);
