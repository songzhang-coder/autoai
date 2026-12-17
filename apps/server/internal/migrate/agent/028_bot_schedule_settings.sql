SET search_path TO agent;

-- Bot 调度节奏：空档唤醒、未完成改期、失败改期（可由雇主在设置页改）。

ALTER TABLE bots ADD COLUMN IF NOT EXISTS idle_wake_hours INTEGER NOT NULL DEFAULT 4;
ALTER TABLE bots ADD COLUMN IF NOT EXISTS incomplete_backoff_minutes INTEGER NOT NULL DEFAULT 10;
ALTER TABLE bots ADD COLUMN IF NOT EXISTS error_backoff_minutes INTEGER NOT NULL DEFAULT 30;
