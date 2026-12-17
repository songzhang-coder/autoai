SET search_path TO agent;

-- 已做过初始安装（商店默认插件与工作空间已有克隆）的用户；之后已装插件完全由用户操作决定。
CREATE TABLE IF NOT EXISTS user_plugin_seeds (
	owner_user_id TEXT PRIMARY KEY,
	seeded_at TEXT NOT NULL
);
