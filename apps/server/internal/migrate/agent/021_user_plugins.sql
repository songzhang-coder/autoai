SET search_path TO agent;

-- 用户已安装的插件：插件名、版本、对齐的提交与该提交的声明文件（清单、ui.json、env.schema、.mcp.json、SKILL.md、图标）。
-- 插件的全部文件在用户每个终端的工作空间 autoai-plugins/<name>/ 里，由平台按本表用 git 拉到 commit。
CREATE TABLE IF NOT EXISTS user_plugins (
	owner_user_id TEXT NOT NULL,
	name TEXT NOT NULL,
	version TEXT NOT NULL,
	commit_sha TEXT NOT NULL,
	auto_update BOOLEAN NOT NULL,
	files JSONB NOT NULL,
	installed_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (owner_user_id, name)
);
