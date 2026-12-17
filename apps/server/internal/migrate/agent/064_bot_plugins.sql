SET search_path TO agent;

-- 已装插件按 bot。用户级 user_plugins / user_env / user_plugin_seeds 留着，
-- 给还没有 bot 的用户在创建第一个 bot 时承接。

CREATE TABLE IF NOT EXISTS bot_plugins (
	bot_id TEXT NOT NULL,
	owner_user_id TEXT NOT NULL,
	name TEXT NOT NULL,
	version TEXT NOT NULL,
	commit_sha TEXT NOT NULL,
	auto_update BOOLEAN NOT NULL,
	files JSONB NOT NULL,
	installed_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (bot_id, name)
);

CREATE INDEX IF NOT EXISTS idx_bot_plugins_owner ON bot_plugins (owner_user_id);

CREATE TABLE IF NOT EXISTS bot_env (
	bot_id TEXT NOT NULL,
	owner_user_id TEXT NOT NULL,
	key TEXT NOT NULL,
	value JSONB NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (bot_id, key)
);

CREATE INDEX IF NOT EXISTS idx_bot_env_owner ON bot_env (owner_user_id);

CREATE TABLE IF NOT EXISTS bot_plugin_seeds (
	bot_id TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL,
	seeded_at TEXT NOT NULL
);

INSERT INTO bot_plugins (bot_id, owner_user_id, name, version, commit_sha, auto_update, files, installed_at, updated_at)
SELECT b.id, p.owner_user_id, p.name, p.version, p.commit_sha, p.auto_update, p.files, p.installed_at, p.updated_at
FROM user_plugins p
JOIN bots b ON b.owner_user_id = p.owner_user_id
ON CONFLICT (bot_id, name) DO NOTHING;

INSERT INTO bot_env (bot_id, owner_user_id, key, value, updated_at)
SELECT b.id, e.owner_user_id, e.key, e.value, e.updated_at
FROM user_env e
JOIN bots b ON b.owner_user_id = e.owner_user_id
ON CONFLICT (bot_id, key) DO NOTHING;

INSERT INTO bot_plugin_seeds (bot_id, owner_user_id, seeded_at)
SELECT b.id, s.owner_user_id, s.seeded_at
FROM user_plugin_seeds s
JOIN bots b ON b.owner_user_id = s.owner_user_id
ON CONFLICT (bot_id) DO NOTHING;
