SET search_path TO agent;

-- Bot 主会话从「会话」列表里拿掉：已绑定的主会话写上 SESSION_HIDDEN。

UPDATE session_overrides o
SET env_json = jsonb_set(COALESCE(o.env_json, '{}'::jsonb), '{SESSION_HIDDEN}', to_jsonb('1'::text), true),
	updated_at = NOW()::text
FROM bots b
WHERE o.session_id = b.session_id AND b.session_id <> '';

INSERT INTO session_overrides (session_id, owner_user_id, env_json, created_at, updated_at)
SELECT b.session_id, b.owner_user_id, jsonb_build_object('SESSION_HIDDEN', '1'), NOW()::text, NOW()::text
FROM bots b
WHERE b.session_id <> ''
	AND NOT EXISTS (SELECT 1 FROM session_overrides o WHERE o.session_id = b.session_id);
