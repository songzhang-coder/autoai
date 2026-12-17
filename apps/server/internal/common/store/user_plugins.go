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

// decodeUserPluginFiles 读声明文件：正规写入是 base64（[]byte JSON）；运维误写成明文 UTF-8 时按字符串收下。
func decodeUserPluginFiles(raw string) (map[string][]byte, error) {
	var typed map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &typed); err != nil {
		return nil, err
	}
	out := make(map[string][]byte, len(typed))
	for key, val := range typed {
		var asBytes []byte
		if err := json.Unmarshal(val, &asBytes); err == nil {
			out[key] = asBytes
			continue
		}
		var asText string
		if err := json.Unmarshal(val, &asText); err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		out[key] = []byte(asText)
	}
	return out, nil
}

// UserPlugin 用户已安装的一个插件：Files 为 Commit 上的声明文件（包内相对路径 → 内容）。
type UserPlugin struct {
	Name        string
	Version     string
	Commit      string
	AutoUpdate  bool
	Files       map[string][]byte
	// FilesErr 声明文件列读不出时的原因；非空则 Files 不可用，解析时进 Bundle.Errors，其余插件照常。
	FilesErr    string
	InstalledAt string
	UpdatedAt   string
}

// ListUserPluginOwners 装过插件的用户，按账号排序。
func (s *Store) ListUserPluginOwners(ctx context.Context) ([]string, error) {
	rows, err := s.query(ctx, `SELECT DISTINCT owner_user_id FROM user_plugins ORDER BY owner_user_id`)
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

// ListUserPlugins 用户已安装的插件，按插件名排序。
// 某一行的声明文件读不出时记下 FilesErr 并继续，其它插件不受影响。
func (s *Store) ListUserPlugins(ctx context.Context, ownerUserID string) ([]UserPlugin, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" {
		return nil, errors.New("owner_user_id is required")
	}
	rows, err := s.query(ctx, `SELECT name, version, commit_sha, auto_update, files, installed_at, updated_at
		FROM user_plugins WHERE owner_user_id = $1 ORDER BY name`, ownerUserID)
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
			slog.Warn("user_plugins files", "user", ownerUserID, "plugin", p.Name, "err", err)
		} else {
			p.Files = decoded
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PutUserPlugin 安装或更新一个插件（按插件名覆盖版本、提交与声明文件，保留首次安装时间）。
func (s *Store) PutUserPlugin(ctx context.Context, ownerUserID string, p UserPlugin) error {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" || strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.Commit) == "" {
		return errors.New("owner_user_id, name and commit are required")
	}
	files, err := json.Marshal(p.Files)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.exec(ctx, `INSERT INTO user_plugins (owner_user_id, name, version, commit_sha, auto_update, files, installed_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $7)
		ON CONFLICT (owner_user_id, name) DO UPDATE SET version = EXCLUDED.version, commit_sha = EXCLUDED.commit_sha,
			auto_update = EXCLUDED.auto_update, files = EXCLUDED.files, updated_at = EXCLUDED.updated_at`,
		ownerUserID, p.Name, p.Version, p.Commit, p.AutoUpdate, string(files), now)
	return err
}

// DeleteUserPlugin 卸载一个插件；未安装时返回 false。
func (s *Store) DeleteUserPlugin(ctx context.Context, ownerUserID, name string) (bool, error) {
	res, err := s.exec(ctx, `DELETE FROM user_plugins WHERE owner_user_id = $1 AND name = $2`, strings.TrimSpace(ownerUserID), strings.TrimSpace(name))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// UserPluginsSeeded 用户是否已做过初始安装。
func (s *Store) UserPluginsSeeded(ctx context.Context, ownerUserID string) (bool, error) {
	var n int
	err := s.queryRow(ctx, `SELECT COUNT(*) FROM user_plugin_seeds WHERE owner_user_id = $1`, strings.TrimSpace(ownerUserID)).Scan(&n)
	return n > 0, err
}

// MarkUserPluginsSeeded 记下用户已做过初始安装。
func (s *Store) MarkUserPluginsSeeded(ctx context.Context, ownerUserID string) error {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" {
		return errors.New("owner_user_id is required")
	}
	_, err := s.exec(ctx, `INSERT INTO user_plugin_seeds (owner_user_id, seeded_at) VALUES ($1, $2) ON CONFLICT (owner_user_id) DO NOTHING`,
		ownerUserID, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}
