SET search_path TO agent;

-- 平台默认模型服务商（Web 设置页 / Onboarding 使用）。
-- 密钥只存服务端；列表/状态 API 只返回 hasApiKey/hasAuthToken，不返回明文。
CREATE TABLE IF NOT EXISTS llm_providers (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	protocol TEXT NOT NULL,
	base_url TEXT NOT NULL DEFAULT '',
	model TEXT NOT NULL,
	api_key TEXT NOT NULL DEFAULT '',
	auth_token TEXT NOT NULL DEFAULT '',
	is_default BOOLEAN NOT NULL DEFAULT FALSE,
	created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
	updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 至多一个默认服务商；事务内切换默认时先清旧默认再设置新默认。
CREATE UNIQUE INDEX IF NOT EXISTS idx_llm_providers_one_default
	ON llm_providers (is_default)
	WHERE is_default;

CREATE INDEX IF NOT EXISTS idx_llm_providers_updated_at ON llm_providers (updated_at DESC);
