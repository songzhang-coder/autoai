SET search_path TO agent;

-- 会话归档：左栏「归档」只打标记，不物理删除；数据保留，列表查询过滤掉。
-- 空白 '' 表示未归档，归档写入 RFC3339 时间戳。
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS archived_at TEXT NOT NULL DEFAULT '';
