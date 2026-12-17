SET search_path TO agent;

-- 桌面客户端安装包版本：按平台 + semver 唯一；published_at 非空表示已发布。
CREATE TABLE IF NOT EXISTS client_releases (
	id TEXT PRIMARY KEY,
	platform TEXT NOT NULL,
	version TEXT NOT NULL,
	filename TEXT NOT NULL DEFAULT '',
	notes TEXT NOT NULL DEFAULT '',
	force_update BOOLEAN NOT NULL DEFAULT FALSE,
	published_at TEXT NOT NULL DEFAULT '',
	publisher TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE (platform, version)
);

CREATE INDEX IF NOT EXISTS idx_client_releases_platform_pub
	ON client_releases (platform, published_at);
