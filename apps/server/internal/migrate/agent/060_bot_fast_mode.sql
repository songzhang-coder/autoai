SET search_path TO agent;

-- 快速模式：本尊主会话走追加协议；默认关闭。
ALTER TABLE bots ADD COLUMN IF NOT EXISTS fast_mode BOOLEAN NOT NULL DEFAULT FALSE;
