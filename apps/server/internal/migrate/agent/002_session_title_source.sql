SET search_path TO agent;

-- 会话标题来源：'' / 'ai' = 模型生成（左栏按 AI 标题展示），'user' = 用户显式改名（AI 不得覆盖）。
-- 存量行的 '' 视为 AI 标题：允许后续重新生成，用来修复被思考草稿/工具标题污染的旧标题。
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS title_source TEXT NOT NULL DEFAULT '';
