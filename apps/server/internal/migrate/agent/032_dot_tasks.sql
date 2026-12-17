SET search_path TO agent;

-- Dot 任务看板（对用户可见的 Activity）；dot_activity 仍作审计事件流。

CREATE TABLE IF NOT EXISTS dot_tasks (
	id TEXT PRIMARY KEY,
	dot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
	title TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'in_progress',
	kind TEXT NOT NULL DEFAULT 'general',
	work_session_id TEXT NOT NULL DEFAULT '',
	outbox_id TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_dot_tasks_dot_status ON dot_tasks (dot_id, status, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_dot_tasks_dot_created ON dot_tasks (dot_id, created_at DESC);

ALTER TABLE dot_outbox ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'general';
