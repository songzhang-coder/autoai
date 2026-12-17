SET search_path TO agent;

-- 会话所属 Bot：空字符串为普通会话，否则为对应 Bot 的主会话。

ALTER TABLE sessions ADD COLUMN IF NOT EXISTS bot_id TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ALTER COLUMN bot_id SET DEFAULT '';
UPDATE sessions SET bot_id = '' WHERE bot_id = '0';

UPDATE sessions s
SET bot_id = b.id
FROM bots b
WHERE b.session_id = s.id AND b.session_id <> '';

CREATE INDEX IF NOT EXISTS idx_sessions_owner_bot ON sessions (owner_user_id, bot_id);
