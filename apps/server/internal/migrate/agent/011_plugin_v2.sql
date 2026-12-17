SET search_path TO agent;

-- Plugin API V2 state is release-pinned. The release tree SHA makes a grant
-- invalid automatically when plugin code changes.
CREATE TABLE IF NOT EXISTS plugin_installations (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	extension_id TEXT NOT NULL REFERENCES plugin_extensions(id) ON DELETE CASCADE,
	release_id TEXT NOT NULL REFERENCES plugin_releases(id) ON DELETE CASCADE,
	enabled BOOLEAN NOT NULL DEFAULT FALSE,
	installed_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (user_id, extension_id)
);

CREATE INDEX IF NOT EXISTS idx_plugin_installations_release
	ON plugin_installations(release_id);

CREATE TABLE IF NOT EXISTS plugin_settings (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	extension_id TEXT NOT NULL REFERENCES plugin_extensions(id) ON DELETE CASCADE,
	release_id TEXT NOT NULL REFERENCES plugin_releases(id) ON DELETE CASCADE,
	settings_json JSONB NOT NULL DEFAULT '{}',
	version INTEGER NOT NULL DEFAULT 0,
	fingerprint TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (user_id, extension_id)
);

CREATE TABLE IF NOT EXISTS plugin_capability_grants (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	extension_id TEXT NOT NULL REFERENCES plugin_extensions(id) ON DELETE CASCADE,
	release_tree_sha TEXT NOT NULL,
	capability TEXT NOT NULL,
	resource TEXT NOT NULL DEFAULT '',
	remember BOOLEAN NOT NULL DEFAULT FALSE,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (user_id, extension_id, release_tree_sha, capability, resource)
);

CREATE TABLE IF NOT EXISTS plugin_session_storage (
	session_id TEXT NOT NULL,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	extension_id TEXT NOT NULL REFERENCES plugin_extensions(id) ON DELETE CASCADE,
	key TEXT NOT NULL,
	value_json JSONB NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (session_id, extension_id, key)
);

CREATE INDEX IF NOT EXISTS idx_plugin_session_storage_user
	ON plugin_session_storage(user_id, extension_id);
