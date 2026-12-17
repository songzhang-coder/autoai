SET search_path TO agent;

-- Dot V2：Jobs / Runs / Cards / Asks / Proposals（身份仍挂 bots 一人一档）。

ALTER TABLE bots ADD COLUMN IF NOT EXISTS quiet_hours_json TEXT NOT NULL DEFAULT '';
ALTER TABLE bots ADD COLUMN IF NOT EXISTS daily_run_limit INTEGER NOT NULL DEFAULT 48;

CREATE TABLE IF NOT EXISTS dot_jobs (
	id TEXT PRIMARY KEY,
	dot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
	title TEXT NOT NULL DEFAULT '',
	instruction TEXT NOT NULL DEFAULT '',
	acceptance TEXT NOT NULL DEFAULT '',
	trigger TEXT NOT NULL DEFAULT 'manual',
	schedule TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'active',
	priority INTEGER NOT NULL DEFAULT 1,
	next_run_at TEXT NOT NULL DEFAULT '',
	last_run_at TEXT NOT NULL DEFAULT '',
	workspace_device TEXT NOT NULL DEFAULT '',
	notify_policy TEXT NOT NULL DEFAULT 'always',
	budget_json TEXT NOT NULL DEFAULT '{}',
	last_outcome TEXT NOT NULL DEFAULT '',
	fail_count INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_dot_jobs_due ON dot_jobs (status, next_run_at);
CREATE INDEX IF NOT EXISTS idx_dot_jobs_dot ON dot_jobs (dot_id, status, updated_at DESC);

CREATE TABLE IF NOT EXISTS dot_runs (
	id TEXT PRIMARY KEY,
	dot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
	job_id TEXT NOT NULL REFERENCES dot_jobs(id) ON DELETE CASCADE,
	session_id TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'running',
	outcome_json TEXT NOT NULL DEFAULT '{}',
	error_text TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL,
	ended_at TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_dot_runs_job ON dot_runs (job_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_dot_runs_dot_status ON dot_runs (dot_id, status, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_dot_runs_session ON dot_runs (session_id);

CREATE TABLE IF NOT EXISTS dot_cards (
	id TEXT PRIMARY KEY,
	dot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
	job_id TEXT NOT NULL DEFAULT '',
	run_id TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL DEFAULT 'result',
	title TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '',
	body_json TEXT NOT NULL DEFAULT '{}',
	pinned INTEGER NOT NULL DEFAULT 0,
	read_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_dot_cards_dot ON dot_cards (dot_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_dot_cards_unread ON dot_cards (dot_id, read_at, created_at DESC);

CREATE TABLE IF NOT EXISTS dot_asks (
	id TEXT PRIMARY KEY,
	dot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
	job_id TEXT NOT NULL DEFAULT '',
	run_id TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL DEFAULT 'general',
	prompt TEXT NOT NULL DEFAULT '',
	options_json TEXT NOT NULL DEFAULT '[]',
	status TEXT NOT NULL DEFAULT 'open',
	answer TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_dot_asks_dot_status ON dot_asks (dot_id, status, created_at DESC);

CREATE TABLE IF NOT EXISTS dot_proposals (
	id TEXT PRIMARY KEY,
	dot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
	title TEXT NOT NULL DEFAULT '',
	instruction TEXT NOT NULL DEFAULT '',
	trigger TEXT NOT NULL DEFAULT 'manual',
	schedule TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_dot_proposals_dot ON dot_proposals (dot_id, status, created_at DESC);

CREATE TABLE IF NOT EXISTS dot_feedback (
	id TEXT PRIMARY KEY,
	dot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
	target_kind TEXT NOT NULL DEFAULT 'card',
	target_id TEXT NOT NULL DEFAULT '',
	value TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_dot_feedback_dot ON dot_feedback (dot_id, created_at DESC);
