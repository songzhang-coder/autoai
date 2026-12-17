SET search_path TO agent;

-- 看板预览口：用户 + bot + 物理机（node）固定绑定，云桌重建只读库复用。
CREATE TABLE IF NOT EXISTS desk_publish_bindings (
	user_id TEXT NOT NULL,
	bot_id TEXT NOT NULL,
	node_id TEXT NOT NULL,
	port INT NOT NULL CHECK (port > 0 AND port < 65536),
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (user_id, bot_id, node_id),
	UNIQUE (node_id, port)
);

CREATE INDEX IF NOT EXISTS desk_publish_bindings_user_node_idx
	ON desk_publish_bindings (user_id, node_id);
