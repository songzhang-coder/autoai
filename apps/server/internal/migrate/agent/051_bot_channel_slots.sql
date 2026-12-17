SET search_path TO agent;

-- 助手绑定的 channel 插槽（JSON 数组，元素 "plugin/slotId"）。
ALTER TABLE bots ADD COLUMN IF NOT EXISTS channel_slots TEXT NOT NULL DEFAULT '';
