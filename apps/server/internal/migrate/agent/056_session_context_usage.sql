SET search_path TO agent;

-- 会话当前 Context Usage 状态：最后一次模型请求的真实占用快照（总量 + 分项）。
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS context_usage JSONB;
