SET search_path TO agent;

-- Each AutoAI user gets one private GitLab project managed through the GitLab API.
CREATE TABLE IF NOT EXISTS gitlab_user_identities (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	gitlab_user_id BIGINT NOT NULL UNIQUE,
	username TEXT NOT NULL UNIQUE,
	project_id BIGINT NOT NULL UNIQUE,
	project_path TEXT NOT NULL UNIQUE,
	access_token_encrypted TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS user_plugin_projects (
	owner_user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	initialized BOOLEAN NOT NULL DEFAULT FALSE,
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS plugin_publications (
	id TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	plugin_name TEXT NOT NULL,
	version TEXT NOT NULL,
	source_project_id BIGINT NOT NULL,
	source_commit_sha TEXT NOT NULL DEFAULT '',
	public_commit_sha TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE (owner_user_id, plugin_name, version)
);

CREATE INDEX IF NOT EXISTS idx_plugin_publications_name_status
	ON plugin_publications(plugin_name, status, updated_at DESC);

CREATE TABLE IF NOT EXISTS plugin_publication_owners (
	plugin_name TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
	latest_version TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
