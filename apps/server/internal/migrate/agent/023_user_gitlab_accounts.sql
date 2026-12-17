SET search_path TO agent;

-- 平台用户对应的 GitLab 账号与个人访问令牌（权威存库；工作区只经 desk 写插件用凭据副本）。
CREATE TABLE IF NOT EXISTS user_gitlab_accounts (
	owner_user_id TEXT PRIMARY KEY,
	username TEXT NOT NULL,
	gitlab_user_id BIGINT NOT NULL,
	token TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
