SET search_path TO agent;

-- 插件分发改为 Codex 市场模型：市场 = git 仓库里的 .agents/plugins/marketplace.json，
-- 插件条目与版本由网关同步市场仓库生成，不再接收上传。
DROP TABLE IF EXISTS plugin_shares;
DROP TABLE IF EXISTS plugin_releases;
DROP TABLE IF EXISTS plugin_extensions;

-- 市场：name 取自 marketplace.json 的 name，全站唯一，同时是插件包落盘目录名。
-- visibility=private 只有添加者可见可装；shared 全站可见可装。
CREATE TABLE plugin_marketplaces (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	display_name TEXT NOT NULL DEFAULT '',
	url TEXT NOT NULL,
	ref TEXT NOT NULL DEFAULT '',
	owner_user_id TEXT NOT NULL,
	visibility TEXT NOT NULL DEFAULT 'private',
	head_sha TEXT NOT NULL DEFAULT '',
	sync_error TEXT NOT NULL DEFAULT '',
	synced_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

-- 市场里的插件条目：listed=false 表示已从 marketplace.json 移除（已装用户继续可用）。
-- installation 取 Codex policy.installation：AVAILABLE / INSTALLED_BY_DEFAULT / NOT_AVAILABLE。
CREATE TABLE plugin_extensions (
	id TEXT PRIMARY KEY,
	marketplace_id TEXT NOT NULL REFERENCES plugin_marketplaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	display_name TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	installation TEXT NOT NULL DEFAULT 'AVAILABLE',
	latest_version TEXT NOT NULL DEFAULT '',
	listed BOOLEAN NOT NULL DEFAULT TRUE,
	sync_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE (marketplace_id, name)
);

CREATE INDEX idx_plugin_extensions_name ON plugin_extensions(name);

-- 插件版本：同一 version 只对应一个 git tree；tree 变了必须升版本号。
CREATE TABLE plugin_releases (
	id TEXT PRIMARY KEY,
	extension_id TEXT NOT NULL REFERENCES plugin_extensions(id) ON DELETE CASCADE,
	version TEXT NOT NULL,
	tree_sha TEXT NOT NULL,
	commit_sha TEXT NOT NULL,
	storage_path TEXT NOT NULL,
	manifest_json JSONB NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	UNIQUE (extension_id, version)
);

-- 用户安装列表改为 {marketplace,name,version}，从市场重新安装。
UPDATE user_plugin_bindings SET plugins_json = '[]'::jsonb, fingerprint = '';
