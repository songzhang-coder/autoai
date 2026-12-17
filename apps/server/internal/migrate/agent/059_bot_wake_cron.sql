SET search_path TO agent;

-- 助手站立 cron 唤醒（JSON 数组）；开轮清空 wake_text 后仍保留。
ALTER TABLE bots ADD COLUMN IF NOT EXISTS wake_cron TEXT NOT NULL DEFAULT '';
