SET search_path TO agent;

-- 用户反馈：登录用户提交，运维查库；本阶段无管理后台。

CREATE TABLE IF NOT EXISTS user_feedback (
	id BIGSERIAL PRIMARY KEY,
	owner_user_id TEXT NOT NULL,
	category TEXT NOT NULL,
	title TEXT NOT NULL,
	body TEXT NOT NULL,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_user_feedback_owner_created
	ON user_feedback (owner_user_id, created_at DESC);
