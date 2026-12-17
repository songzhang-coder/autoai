package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// ListBotPluginOwners 装过插件的用户，按账号排序。
func (s *Store) ListBotPluginOwners(ctx context.Context) ([]string, error) {
	rows, err := s.query(ctx, `SELECT DISTINCT owner_user_id FROM bot_plugins ORDER BY owner_user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

// ListBotPlugins 这个 bot 已安装的插件，按插件名排序。
// user 非空时同时核对 owner_user_id。某一行的声明文件读不出时记下 FilesErr 并继续。
func (s *Store) ListBotPlugins(ctx context.Context, user, botID string) ([]UserPlugin, error) {
	user, botID = strings.TrimSpace(user), strings.TrimSpace(botID)
	if botID == "" {
		return nil, errors.New("bot_id is required")
	}
	q := `SELECT name, version, commit_sha, auto_update, files, installed_at, updated_at
		FROM bot_plugins WHERE bot_id = $1`
	args := []any{botID}
	if user != "" {
		q += ` AND owner_user_id = $2`
		args = append(args, user)
	}
	q += ` ORDER BY name`
	rows, err := s.query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserPlugin
	for rows.Next() {
		var p UserPlugin
		var files string
		if err := rows.Scan(&p.Name, &p.Version, &p.Commit, &p.AutoUpdate, &files, &p.InstalledAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		decoded, err := decodeUserPluginFiles(files)
		if err != nil {
			p.FilesErr = err.Error()
			slog.Warn("bot_plugins files", "user", user, "bot", botID, "plugin", p.Name, "err", err)
		} else {
			p.Files = decoded
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PutBotPlugin 给这个 bot 安装或更新一个插件。
func (s *Store) PutBotPlugin(ctx context.Context, user, botID string, p UserPlugin) error {
	user, botID = strings.TrimSpace(user), strings.TrimSpace(botID)
	if user == "" || botID == "" || strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.Commit) == "" {
		return errors.New("owner_user_id, bot_id, name and commit are required")
	}
	files, err := json.Marshal(p.Files)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.exec(ctx, `INSERT INTO bot_plugins (bot_id, owner_user_id, name, version, commit_sha, auto_update, files, installed_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $8)
		ON CONFLICT (bot_id, name) DO UPDATE SET version = EXCLUDED.version, commit_sha = EXCLUDED.commit_sha,
			auto_update = EXCLUDED.auto_update, files = EXCLUDED.files, updated_at = EXCLUDED.updated_at`,
		botID, user, p.Name, p.Version, p.Commit, p.AutoUpdate, string(files), now)
	return err
}

// DeleteBotPlugin 卸掉这个 bot 的一个插件；未安装时返回 false。
func (s *Store) DeleteBotPlugin(ctx context.Context, user, botID, name string) (bool, error) {
	user, botID, name = strings.TrimSpace(user), strings.TrimSpace(botID), strings.TrimSpace(name)
	q := `DELETE FROM bot_plugins WHERE bot_id = $1 AND name = $2`
	args := []any{botID, name}
	if user != "" {
		q += ` AND owner_user_id = $3`
		args = append(args, user)
	}
	res, err := s.exec(ctx, q, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// BotPluginsSeeded 这个 bot 是否已做过初始安装。
func (s *Store) BotPluginsSeeded(ctx context.Context, botID string) (bool, error) {
	var n int
	err := s.queryRow(ctx, `SELECT COUNT(*) FROM bot_plugin_seeds WHERE bot_id = $1`, strings.TrimSpace(botID)).Scan(&n)
	return n > 0, err
}

// MarkBotPluginsSeeded 记下这个 bot 已做过初始安装。
func (s *Store) MarkBotPluginsSeeded(ctx context.Context, user, botID string) error {
	user, botID = strings.TrimSpace(user), strings.TrimSpace(botID)
	if user == "" || botID == "" {
		return errors.New("owner_user_id and bot_id are required")
	}
	_, err := s.exec(ctx, `INSERT INTO bot_plugin_seeds (bot_id, owner_user_id, seeded_at) VALUES ($1, $2, $3)
		ON CONFLICT (bot_id) DO NOTHING`,
		botID, user, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

// UserHasPerBotPlugins 该用户是否已有任何 bot 的插件行或种子标记。
func (s *Store) UserHasPerBotPlugins(ctx context.Context, user string) (bool, error) {
	user = strings.TrimSpace(user)
	if user == "" {
		return false, errors.New("owner_user_id is required")
	}
	var n int
	err := s.queryRow(ctx, `SELECT
		(SELECT COUNT(*) FROM bot_plugins WHERE owner_user_id = $1) +
		(SELECT COUNT(*) FROM bot_plugin_seeds WHERE owner_user_id = $1)`, user).Scan(&n)
	return n > 0, err
}

// InheritLegacyPlugins 这个用户还没有任何 bot 级插件时，把 user_plugins / user_env / 种子标记复制到 botID。
// 复制了插件、设置或种子时返回 true，调用方据此跳过默认安装。已有 bot 级数据时返回 false。
func (s *Store) InheritLegacyPlugins(ctx context.Context, user, botID string) (bool, error) {
	user, botID = strings.TrimSpace(user), strings.TrimSpace(botID)
	if user == "" || botID == "" {
		return false, errors.New("owner_user_id and bot_id are required")
	}
	seeded, err := s.BotPluginsSeeded(ctx, botID)
	if err != nil {
		return false, err
	}
	if seeded {
		return true, nil
	}
	tx, err := s.beginTx(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := s.execTx(ctx, tx, `SELECT pg_advisory_xact_lock(hashtext($1)::bigint)`, "bot-plugins:"+user); err != nil {
		return false, err
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM bot_plugins WHERE owner_user_id = $1) +
		(SELECT COUNT(*) FROM bot_plugin_seeds WHERE owner_user_id = $1)`, user).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, tx.Commit()
	}
	pluginsRes, err := s.execTx(ctx, tx, `INSERT INTO bot_plugins (bot_id, owner_user_id, name, version, commit_sha, auto_update, files, installed_at, updated_at)
		SELECT $1, owner_user_id, name, version, commit_sha, auto_update, files, installed_at, updated_at
		FROM user_plugins WHERE owner_user_id = $2
		ON CONFLICT (bot_id, name) DO NOTHING`, botID, user)
	if err != nil {
		return false, err
	}
	pluginN, err := pluginsRes.RowsAffected()
	if err != nil {
		return false, err
	}
	envRes, err := s.execTx(ctx, tx, `INSERT INTO bot_env (bot_id, owner_user_id, key, value, updated_at)
		SELECT $1, owner_user_id, key, value, updated_at FROM user_env WHERE owner_user_id = $2
		ON CONFLICT (bot_id, key) DO NOTHING`, botID, user)
	if err != nil {
		return false, err
	}
	envN, err := envRes.RowsAffected()
	if err != nil {
		return false, err
	}
	var legacySeed int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_plugin_seeds WHERE owner_user_id = $1`, user).Scan(&legacySeed); err != nil {
		return false, err
	}
	if legacySeed > 0 {
		if _, err := s.execTx(ctx, tx, `INSERT INTO bot_plugin_seeds (bot_id, owner_user_id, seeded_at)
			SELECT $1, owner_user_id, seeded_at FROM user_plugin_seeds WHERE owner_user_id = $2
			ON CONFLICT (bot_id) DO NOTHING`, botID, user); err != nil {
			return false, err
		}
	}
	inherited := legacySeed > 0 || pluginN > 0 || envN > 0
	if inherited && legacySeed == 0 {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		if _, err := s.execTx(ctx, tx, `INSERT INTO bot_plugin_seeds (bot_id, owner_user_id, seeded_at) VALUES ($1, $2, $3)
			ON CONFLICT (bot_id) DO NOTHING`, botID, user, now); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return inherited, nil
}

// ListBotIDsForTerminal 主会话绑定了这台终端的 bot。
func (s *Store) ListBotIDsForTerminal(ctx context.Context, user, terminal string) ([]string, error) {
	user, terminal = strings.TrimSpace(user), strings.TrimSpace(terminal)
	if user == "" || terminal == "" {
		return nil, nil
	}
	rows, err := s.query(ctx, `SELECT b.id FROM bots b
		JOIN session_overrides o ON o.session_id = b.session_id AND o.owner_user_id = b.owner_user_id
		WHERE b.owner_user_id = $1 AND b.session_id <> ''
		  AND COALESCE(o.env_json->>'WS_WORKSPACE_DEVICE', '') = $2
		ORDER BY b.id`, user, terminal)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

// GetBotEnv 读取这个 bot 的持久环境。
func (s *Store) GetBotEnv(ctx context.Context, user, botID string) (map[string]any, error) {
	user, botID = strings.TrimSpace(user), strings.TrimSpace(botID)
	if botID == "" {
		return map[string]any{}, nil
	}
	q := `SELECT key, value FROM bot_env WHERE bot_id = $1`
	args := []any{botID}
	if user != "" {
		q += ` AND owner_user_id = $2`
		args = append(args, user)
	}
	rows, err := s.query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]any{}
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			return nil, err
		}
		var value any
		if err := json.Unmarshal([]byte(raw), &value); err != nil {
			return nil, fmt.Errorf("bot_env %s: %w", key, err)
		}
		out[key] = value
	}
	return out, rows.Err()
}

// PatchBotEnv 在一个事务里写入这个 bot 的持久环境：值为 nil 删除该键。
func (s *Store) PatchBotEnv(ctx context.Context, user, botID string, patch map[string]any) error {
	user, botID = strings.TrimSpace(user), strings.TrimSpace(botID)
	if user == "" || botID == "" {
		return errors.New("owner_user_id and bot_id are required")
	}
	if len(patch) == 0 {
		return nil
	}
	tx, err := s.beginTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for key, value := range patch {
		if value == nil {
			if _, err := s.execTx(ctx, tx, `DELETE FROM bot_env WHERE bot_id = $1 AND owner_user_id = $2 AND key = $3`, botID, user, key); err != nil {
				return err
			}
			continue
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("bot_env %s: %w", key, err)
		}
		if len(raw) > userEnvValueLimit {
			return fmt.Errorf("bot_env %s 超过 %d 字节", key, userEnvValueLimit)
		}
		if _, err := s.execTx(ctx, tx, `INSERT INTO bot_env (bot_id, owner_user_id, key, value, updated_at)
			VALUES ($1, $2, $3, $4::jsonb, $5)
			ON CONFLICT (bot_id, key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at`,
			botID, user, key, string(raw), now); err != nil {
			return err
		}
	}
	return tx.Commit()
}
