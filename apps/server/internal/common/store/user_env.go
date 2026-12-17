package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// userEnvValueLimit 单个用户级环境变量 JSON 编码后的上限。
const userEnvValueLimit = 256 * 1024

// GetUserEnv 读取用户级环境变量全部键；值为 JSON 解码结果（字符串、数字、布尔、数组或对象）。
func (s *Store) GetUserEnv(ctx context.Context, ownerUserID string) (map[string]any, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" {
		return nil, errors.New("owner_user_id is required")
	}
	rows, err := s.query(ctx, `SELECT key, value FROM user_env WHERE owner_user_id = $1`, ownerUserID)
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
			return nil, fmt.Errorf("user_env %s: %w", key, err)
		}
		out[key] = value
	}
	return out, rows.Err()
}

// PatchUserEnv 在一个事务里写入用户级环境变量：值为 nil 删除该键，其余键整体替换为新值。
func (s *Store) PatchUserEnv(ctx context.Context, ownerUserID string, patch map[string]any) error {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" {
		return errors.New("owner_user_id is required")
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
			if _, err := s.execTx(ctx, tx, `DELETE FROM user_env WHERE owner_user_id = $1 AND key = $2`, ownerUserID, key); err != nil {
				return err
			}
			continue
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("user_env %s: %w", key, err)
		}
		if len(raw) > userEnvValueLimit {
			return fmt.Errorf("user_env %s 超过 %d 字节", key, userEnvValueLimit)
		}
		if _, err := s.execTx(ctx, tx, `INSERT INTO user_env (owner_user_id, key, value, updated_at)
			VALUES ($1, $2, $3::jsonb, $4)
			ON CONFLICT (owner_user_id, key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at`,
			ownerUserID, key, string(raw), now); err != nil {
			return err
		}
	}
	return tx.Commit()
}
