SET search_path TO agent;

-- 助手绑定的唤醒插槽（JSON 数组，元素 "plugin/slotId"）。
ALTER TABLE bots ADD COLUMN IF NOT EXISTS wake_slots TEXT NOT NULL DEFAULT '';
