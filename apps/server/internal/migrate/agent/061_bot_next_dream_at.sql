SET search_path TO agent;

-- 做梦专用闹钟，与 next_wake_at（工作/跟进）分离；互不抢轮。
ALTER TABLE bots ADD COLUMN IF NOT EXISTS next_dream_at TEXT NOT NULL DEFAULT '';
