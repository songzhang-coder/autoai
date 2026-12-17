SET search_path TO agent;

-- Dot 自主工作：一人一档、主会话、自调度睡眠、AskUser 外联。
-- 物理表仍用 bots（兼容存量）；语义上为 dots。

ALTER TABLE bots ADD COLUMN IF NOT EXISTS home_session_id TEXT NOT NULL DEFAULT '';
ALTER TABLE bots ADD COLUMN IF NOT EXISTS next_wake_at TEXT NOT NULL DEFAULT '';
ALTER TABLE bots ADD COLUMN IF NOT EXISTS wake_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE bots ADD COLUMN IF NOT EXISTS continue_streak INTEGER NOT NULL DEFAULT 0;

-- 每用户只保留一条 Dot：删除其余（级联记忆/日程/技能）。
WITH ranked AS (
	SELECT id,
		ROW_NUMBER() OVER (PARTITION BY owner_user_id ORDER BY updated_at DESC) AS rn
	FROM bots
)
DELETE FROM bots WHERE id IN (SELECT id FROM ranked WHERE rn > 1);

CREATE UNIQUE INDEX IF NOT EXISTS idx_bots_owner_one ON bots (owner_user_id);

CREATE TABLE IF NOT EXISTS dot_outbox (
	id TEXT PRIMARY KEY,
	dot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
	prompt TEXT NOT NULL DEFAULT '',
	options_json TEXT NOT NULL DEFAULT '[]',
	status TEXT NOT NULL DEFAULT 'open',
	answer TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_dot_outbox_dot_status ON dot_outbox (dot_id, status, created_at DESC);

-- 用户级日程（agenda 插件）；与 Dot 叫醒解耦。
CREATE TABLE IF NOT EXISTS agenda_items (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	kind TEXT NOT NULL DEFAULT 'work',
	title TEXT NOT NULL DEFAULT '',
	body TEXT NOT NULL DEFAULT '',
	priority INTEGER NOT NULL DEFAULT 0,
	due_at TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'open',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_agenda_items_user_due ON agenda_items (user_id, status, due_at, priority DESC);

-- 从旧 bot_agenda 迁到用户级（按 bot owner）。
INSERT INTO agenda_items (id, user_id, kind, title, body, priority, due_at, status, created_at, updated_at)
SELECT a.id, b.owner_user_id, a.kind, a.title, a.body, a.priority, a.due_at, a.status, a.created_at, a.updated_at
FROM bot_agenda a
INNER JOIN bots b ON b.id = a.bot_id
ON CONFLICT (id) DO NOTHING;
