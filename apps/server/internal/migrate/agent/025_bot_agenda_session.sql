SET search_path TO agent;

-- 每条 agenda 独立会话；Bot 档案不再绑定主会话。

ALTER TABLE bot_agenda ADD COLUMN IF NOT EXISTS session_id TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_bot_agenda_session ON bot_agenda (bot_id, session_id);

ALTER TABLE bots ADD COLUMN IF NOT EXISTS workspace_device TEXT NOT NULL DEFAULT '';
ALTER TABLE bots ADD COLUMN IF NOT EXISTS workspace_device_label TEXT NOT NULL DEFAULT '';

ALTER TABLE bots DROP CONSTRAINT IF EXISTS bots_session_id_key;
ALTER TABLE bots DROP COLUMN IF EXISTS session_id;
