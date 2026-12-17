SET search_path TO agent;

-- 用户与会话。agent 概念已彻底移除：session 归属按 owner_user_id 单租户。
-- model/providers 走环境变量，tools 默认，不再有 agent_configs / agent_config_env。

CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	display_name TEXT NOT NULL DEFAULT '',
	email TEXT NOT NULL DEFAULT '',
	avatar_url TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS user_identities (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	provider TEXT NOT NULL,
	provider_uid TEXT NOT NULL,
	email TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	UNIQUE (provider, provider_uid)
);

CREATE INDEX IF NOT EXISTS idx_user_identities_user_id ON user_identities(user_id);
CREATE INDEX IF NOT EXISTS idx_user_identities_email ON user_identities(email);
CREATE INDEX IF NOT EXISTS idx_users_email ON users(email);

CREATE TABLE IF NOT EXISTS sessions (
	id TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	first_prompt TEXT NOT NULL DEFAULT '',
	event_count INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_sessions_owner_updated ON sessions (owner_user_id, updated_at);

CREATE TABLE IF NOT EXISTS session_events (
	id TEXT PRIMARY KEY,
	session_id TEXT NOT NULL,
	event_type TEXT NOT NULL,
	payload_json JSONB NOT NULL,
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_session_events_session_created ON session_events (session_id, created_at);

-- session_overrides 记录已创建但尚未发消息的空会话；归属按 owner_user_id。
CREATE TABLE IF NOT EXISTS session_overrides (
	session_id TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL DEFAULT '',
	env_json JSONB NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_session_overrides_owner_updated ON session_overrides (owner_user_id, updated_at);

CREATE TABLE IF NOT EXISTS auth_credentials (
	id TEXT PRIMARY KEY,
	provider TEXT NOT NULL,
	payload_json JSONB NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

-- channel 体系：归属按 owner_user_id。
CREATE TABLE IF NOT EXISTS channel_events (
	id TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL DEFAULT '',
	channel_type TEXT NOT NULL,
	peer_id TEXT NOT NULL DEFAULT '',
	message_id TEXT NOT NULL DEFAULT '',
	text TEXT NOT NULL,
	meta_json JSONB NOT NULL DEFAULT '{}',
	status TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS channel_queue (
	id TEXT PRIMARY KEY,
	event_id TEXT NOT NULL,
	owner_user_id TEXT NOT NULL DEFAULT '',
	channel_type TEXT NOT NULL,
	session_id TEXT NOT NULL,
	text TEXT NOT NULL,
	meta_json JSONB NOT NULL DEFAULT '{}',
	status TEXT NOT NULL,
	attempts INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS channel_sessions (
	id TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL DEFAULT '',
	channel_type TEXT NOT NULL,
	session_id TEXT NOT NULL,
	meta_json JSONB NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS channel_outbox (
	id TEXT PRIMARY KEY,
	queue_id TEXT NOT NULL,
	owner_user_id TEXT NOT NULL DEFAULT '',
	channel_type TEXT NOT NULL,
	action TEXT NOT NULL,
	payload_json JSONB NOT NULL DEFAULT '{}',
	receipt_json JSONB NOT NULL DEFAULT '{}',
	status TEXT NOT NULL,
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS session_code_changes (
	session_id TEXT NOT NULL,
	owner_user_id TEXT NOT NULL DEFAULT '',
	payload_json JSONB NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (owner_user_id, session_id)
);

CREATE TABLE IF NOT EXISTS pending_prompts (
	id TEXT PRIMARY KEY,
	session_id TEXT NOT NULL,
	owner_user_id TEXT NOT NULL DEFAULT '',
	text TEXT NOT NULL,
	status TEXT NOT NULL,
	meta_json JSONB NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS runtime_packages (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	name TEXT NOT NULL,
	enabled BOOLEAN NOT NULL,
	config_json JSONB NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS runtime_permissions (
	id TEXT PRIMARY KEY,
	session_id TEXT NOT NULL,
	package_id TEXT NOT NULL,
	action TEXT NOT NULL,
	status TEXT NOT NULL,
	payload_json JSONB NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS user_deploy_environments (
	owner_user_id TEXT PRIMARY KEY,
	environments_json JSONB NOT NULL DEFAULT '[]'::jsonb,
	default_host TEXT NOT NULL DEFAULT '',
	version INT NOT NULL DEFAULT 1,
	fingerprint TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

-- 插件商店与用户插件配置。
CREATE TABLE IF NOT EXISTS plugins (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	version TEXT NOT NULL DEFAULT '1.0.0',
	display_name TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	owner_user_id TEXT NOT NULL DEFAULT 'system',
	visibility TEXT NOT NULL DEFAULT 'private',
	status TEXT NOT NULL DEFAULT 'active',
	source TEXT NOT NULL DEFAULT 'upload',
	storage_path TEXT NOT NULL DEFAULT '',
	manifest_json JSONB NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_plugins_owner ON plugins(owner_user_id);
CREATE INDEX IF NOT EXISTS idx_plugins_visibility ON plugins(visibility);
CREATE INDEX IF NOT EXISTS idx_plugins_status ON plugins(status);

CREATE TABLE IF NOT EXISTS plugin_shares (
	plugin_id TEXT NOT NULL,
	grantee_user_id TEXT NOT NULL,
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	PRIMARY KEY (plugin_id, grantee_user_id)
);

CREATE INDEX IF NOT EXISTS idx_plugin_shares_grantee ON plugin_shares(grantee_user_id);

CREATE TABLE IF NOT EXISTS plugin_extensions (
	id TEXT PRIMARY KEY,
	publisher TEXT NOT NULL,
	name TEXT NOT NULL,
	display_name TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	latest_version TEXT NOT NULL DEFAULT '',
	visibility TEXT NOT NULL DEFAULT 'private',
	status TEXT NOT NULL DEFAULT 'active',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE (publisher, name)
);

CREATE INDEX IF NOT EXISTS idx_plugin_extensions_publisher ON plugin_extensions(publisher);
CREATE INDEX IF NOT EXISTS idx_plugin_extensions_visibility ON plugin_extensions(visibility, status);

CREATE TABLE IF NOT EXISTS plugin_releases (
	id TEXT PRIMARY KEY,
	extension_id TEXT NOT NULL,
	version TEXT NOT NULL,
	storage_path TEXT NOT NULL DEFAULT '',
	manifest_json JSONB NOT NULL DEFAULT '{}',
	immutable BOOLEAN NOT NULL DEFAULT FALSE,
	published_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE (extension_id, version)
);

CREATE INDEX IF NOT EXISTS idx_plugin_releases_extension ON plugin_releases(extension_id);

CREATE TABLE IF NOT EXISTS user_plugin_bindings (
	owner_user_id TEXT PRIMARY KEY,
	plugins_json JSONB NOT NULL DEFAULT '[]',
	version INTEGER NOT NULL DEFAULT 0,
	fingerprint TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS user_plugin_settings (
	owner_user_id TEXT NOT NULL,
	namespace TEXT NOT NULL,
	settings_json JSONB NOT NULL DEFAULT '{}',
	version INTEGER NOT NULL DEFAULT 0,
	fingerprint TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (owner_user_id, namespace)
);

CREATE INDEX IF NOT EXISTS idx_user_plugin_settings_ns ON user_plugin_settings(namespace);
