SET search_path TO agent;

-- 每个 Bot 固定 3 条干活会话；指挥会话仍是 bots.session_id。

CREATE TABLE IF NOT EXISTS bot_workers (
	bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
	slot INTEGER NOT NULL,
	session_id TEXT NOT NULL,
	PRIMARY KEY (bot_id, slot),
	CONSTRAINT bot_workers_slot_range CHECK (slot >= 1 AND slot <= 3)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_bot_workers_session ON bot_workers (session_id);
