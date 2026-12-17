SET search_path TO agent;

-- Bot：左栏可增删改查的对话入口；每个 Bot 一条主会话。插件与用户级环境仍按用户。

CREATE TABLE IF NOT EXISTS bots (
	id TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	session_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_bots_owner_updated ON bots (owner_user_id, updated_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_bots_session ON bots (session_id) WHERE session_id <> '';

-- 每个已有会话的用户生成一个 Bot，主会话取最近一条未归档记录。
INSERT INTO bots (id, owner_user_id, title, session_id, created_at, updated_at)
SELECT 'bot-' || s.owner_user_id,
	s.owner_user_id,
	COALESCE(NULLIF(u.display_name, ''), 'Bot'),
	s.id,
	s.created_at,
	s.updated_at
FROM (
	SELECT DISTINCT ON (owner_user_id) owner_user_id, id, created_at, updated_at
	FROM sessions
	WHERE archived_at = '' AND TRIM(owner_user_id) <> ''
	ORDER BY owner_user_id, updated_at DESC, id DESC
) s
LEFT JOIN users u ON u.id = s.owner_user_id
ON CONFLICT (id) DO NOTHING;
