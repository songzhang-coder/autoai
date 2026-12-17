SET search_path TO agent;

-- 做梦由做梦插件的常驻长任务计时，本尊不再保存做梦钟。
ALTER TABLE bots DROP COLUMN IF EXISTS next_dream_at;
ALTER TABLE bots DROP COLUMN IF EXISTS last_dream_at;
