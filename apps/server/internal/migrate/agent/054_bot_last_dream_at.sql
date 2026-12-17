SET search_path TO agent;

ALTER TABLE bots ADD COLUMN IF NOT EXISTS last_dream_at TEXT NOT NULL DEFAULT '';
