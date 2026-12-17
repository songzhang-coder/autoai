SET search_path TO agent;

-- 把 036 引入的 Bot 作用域收回用户：同一用户同一插件/键留最新一行，主键回到 owner_user_id。

DROP TABLE IF EXISTS bots;
DROP INDEX IF EXISTS idx_sessions_bot_updated;

DO $$
BEGIN
	IF EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'user_plugins' AND column_name = 'bot_id'
	) THEN
		DELETE FROM user_plugins
		WHERE ctid IN (
			SELECT ctid FROM (
				SELECT ctid, ROW_NUMBER() OVER (
					PARTITION BY owner_user_id, name ORDER BY updated_at DESC, ctid DESC
				) AS rn
				FROM user_plugins
			) ranked WHERE rn > 1
		);
		ALTER TABLE user_plugins DROP CONSTRAINT IF EXISTS user_plugins_pkey;
		ALTER TABLE user_plugins DROP COLUMN bot_id;
		ALTER TABLE user_plugins ADD PRIMARY KEY (owner_user_id, name);
	END IF;
END $$;

DO $$
BEGIN
	IF EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'user_env' AND column_name = 'bot_id'
	) THEN
		DELETE FROM user_env
		WHERE ctid IN (
			SELECT ctid FROM (
				SELECT ctid, ROW_NUMBER() OVER (
					PARTITION BY owner_user_id, key ORDER BY updated_at DESC, ctid DESC
				) AS rn
				FROM user_env
			) ranked WHERE rn > 1
		);
		ALTER TABLE user_env DROP CONSTRAINT IF EXISTS user_env_pkey;
		ALTER TABLE user_env DROP COLUMN bot_id;
		ALTER TABLE user_env ADD PRIMARY KEY (owner_user_id, key);
	END IF;
END $$;

DO $$
BEGIN
	IF EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'user_plugin_seeds' AND column_name = 'bot_id'
	) THEN
		DELETE FROM user_plugin_seeds
		WHERE ctid IN (
			SELECT ctid FROM (
				SELECT ctid, ROW_NUMBER() OVER (
					PARTITION BY owner_user_id ORDER BY seeded_at DESC, ctid DESC
				) AS rn
				FROM user_plugin_seeds
			) ranked WHERE rn > 1
		);
		ALTER TABLE user_plugin_seeds DROP CONSTRAINT IF EXISTS user_plugin_seeds_pkey;
		ALTER TABLE user_plugin_seeds DROP COLUMN bot_id;
		ALTER TABLE user_plugin_seeds ADD PRIMARY KEY (owner_user_id);
	END IF;
END $$;

ALTER TABLE sessions DROP COLUMN IF EXISTS bot_id;
ALTER TABLE session_overrides DROP COLUMN IF EXISTS bot_id;

UPDATE session_overrides
SET env_json = COALESCE(env_json, '{}'::jsonb) - 'BOT_ID'
WHERE env_json ? 'BOT_ID';
