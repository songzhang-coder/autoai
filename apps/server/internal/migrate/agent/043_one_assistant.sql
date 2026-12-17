SET search_path TO agent;

-- 每人一条助手：留下最近更新的一行，归档其余 Bot 及其会话，并归档留下那一行的干活会话。

WITH ranked AS (
	SELECT id, owner_user_id, session_id,
		ROW_NUMBER() OVER (PARTITION BY owner_user_id ORDER BY updated_at DESC, id DESC) AS rn
	FROM bots
),
extra AS (
	SELECT id, owner_user_id, session_id FROM ranked WHERE rn > 1
)
UPDATE sessions s
SET archived_at = CASE WHEN BTRIM(COALESCE(s.archived_at, '')) = '' THEN TO_CHAR(NOW() AT TIME ZONE 'utc', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') ELSE s.archived_at END
FROM extra e
WHERE s.owner_user_id = e.owner_user_id
	AND (
		s.id = e.session_id
		OR s.bot_id = e.id
		OR s.id IN (SELECT session_id FROM bot_workers WHERE bot_id = e.id)
	);

WITH kept AS (
	SELECT id, owner_user_id, session_id,
		ROW_NUMBER() OVER (PARTITION BY owner_user_id ORDER BY updated_at DESC, id DESC) AS rn
	FROM bots
)
UPDATE sessions s
SET archived_at = CASE WHEN BTRIM(COALESCE(s.archived_at, '')) = '' THEN TO_CHAR(NOW() AT TIME ZONE 'utc', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') ELSE s.archived_at END
FROM kept k
JOIN bot_workers w ON w.bot_id = k.id
WHERE k.rn = 1
	AND s.id = w.session_id
	AND s.owner_user_id = k.owner_user_id
	AND s.id IS DISTINCT FROM k.session_id;

DELETE FROM bots
WHERE id IN (
	SELECT id FROM (
		SELECT id, ROW_NUMBER() OVER (PARTITION BY owner_user_id ORDER BY updated_at DESC, id DESC) AS rn
		FROM bots
	) t WHERE rn > 1
);

DELETE FROM bot_workers;

CREATE UNIQUE INDEX IF NOT EXISTS idx_bots_one_per_owner ON bots (owner_user_id);
