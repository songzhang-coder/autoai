SET search_path TO agent;

-- 模型键由插件内核按 model.provider@1 绑定生成；凭据只存于插件设置（x-secret），会话环境只记引用。
UPDATE session_overrides
SET env_json = env_json - ARRAY[
	'LLM_PROVIDER', 'LLM_BASE_URL', 'LLM_MODEL', 'LLM_API_KEY', 'LLM_AUTH_TOKEN',
	'JENKINS_API_TOKEN'
]
WHERE env_json ?| ARRAY[
	'LLM_PROVIDER', 'LLM_BASE_URL', 'LLM_MODEL', 'LLM_API_KEY', 'LLM_AUTH_TOKEN',
	'JENKINS_API_TOKEN'
];
