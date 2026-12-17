SET search_path TO agent;

-- Bot：自驱动员工（身份、记忆、日程、私有技能）。绑定会话经 bots.session_id 与普通会话列表隔离。

CREATE TABLE IF NOT EXISTS bots (
	id TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	session_id TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'stopped',
	charter TEXT NOT NULL DEFAULT '',
	responsibility TEXT NOT NULL DEFAULT '',
	principles TEXT NOT NULL DEFAULT '',
	profile_version INTEGER NOT NULL DEFAULT 1,
	profile_updated_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE (session_id)
);

CREATE INDEX IF NOT EXISTS idx_bots_owner ON bots (owner_user_id);
CREATE INDEX IF NOT EXISTS idx_bots_owner_status ON bots (owner_user_id, status);

CREATE TABLE IF NOT EXISTS bot_memories (
	id TEXT PRIMARY KEY,
	bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
	kind TEXT NOT NULL DEFAULT 'fact',
	key TEXT NOT NULL DEFAULT '',
	content TEXT NOT NULL DEFAULT '',
	confidence REAL NOT NULL DEFAULT 1,
	source_agenda_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	archived_at TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_bot_memories_bot ON bot_memories (bot_id, archived_at, updated_at DESC);

CREATE TABLE IF NOT EXISTS bot_journal (
	id TEXT PRIMARY KEY,
	bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
	agenda_id TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '',
	lessons TEXT NOT NULL DEFAULT '',
	mood TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_bot_journal_bot ON bot_journal (bot_id, created_at DESC);

CREATE TABLE IF NOT EXISTS bot_agenda (
	id TEXT PRIMARY KEY,
	bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
	kind TEXT NOT NULL DEFAULT 'work',
	title TEXT NOT NULL DEFAULT '',
	body TEXT NOT NULL DEFAULT '',
	priority INTEGER NOT NULL DEFAULT 0,
	due_at TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'open',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_bot_agenda_due ON bot_agenda (bot_id, status, due_at, priority DESC);

CREATE TABLE IF NOT EXISTS bot_skills (
	id TEXT PRIMARY KEY,
	bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	body_md TEXT NOT NULL DEFAULT '',
	version INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE (bot_id, name)
);

CREATE INDEX IF NOT EXISTS idx_bot_skills_bot ON bot_skills (bot_id);
