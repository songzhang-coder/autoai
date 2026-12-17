SET search_path TO agent;

-- 日程只走 agenda_items；Dot 自调度只认 next_wake_at。
DROP TABLE IF EXISTS bot_agenda;

ALTER TABLE bots DROP COLUMN IF EXISTS idle_wake_hours;
ALTER TABLE bots DROP COLUMN IF EXISTS incomplete_backoff_minutes;
ALTER TABLE bots DROP COLUMN IF EXISTS error_backoff_minutes;
