SET search_path TO agent;

-- 用户级环境变量：每个键一行，值为 JSON；键的归属与密钥标记来自插件 ui.json 的 env.schema。
CREATE TABLE IF NOT EXISTS user_env (
	owner_user_id TEXT NOT NULL,
	key TEXT NOT NULL,
	value JSONB NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (owner_user_id, key)
);

-- 官方插件设置的顶层字段搬为同名环境变量；列表字段改为插件前缀的环境变量名。
INSERT INTO user_env (owner_user_id, key, value, updated_at)
SELECT owner_user_id, key, value, updated_at
FROM (
	SELECT s.owner_user_id,
		CASE
			WHEN s.namespace = 'llm' AND e.key = 'providers' THEN 'LLM_PROVIDERS'
			WHEN s.namespace = 'git' AND e.key = 'repos' THEN 'GIT_REPOS'
			ELSE e.key
		END AS key,
		e.value,
		s.updated_at
	FROM user_plugin_settings s, jsonb_each(s.settings_json) e
	WHERE s.namespace IN ('git', 'jenkins', 'llm')
		AND e.value <> 'null'::jsonb
		AND e.value <> '""'::jsonb
) moved
WHERE key ~ '^[A-Z][A-Z0-9_]*$'
ON CONFLICT (owner_user_id, key) DO NOTHING;

DROP TABLE IF EXISTS user_plugin_settings;
