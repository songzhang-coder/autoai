package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// agent_configs / agent_config_env 已随 agent 概念移除。
// model/providers 走环境变量，tools 默认，session override 归属按 owner_user_id。

// mergeSessionOverrideEnv 按 key 合并 session env：patch 有值则覆盖，空串删除该键，未出现的键保留。
func mergeSessionOverrideEnv(existing, patch map[string]string) map[string]string {
	out := make(map[string]string, len(existing)+len(patch))
	for k, v := range existing {
		out[k] = v
	}
	for k, v := range patch {
		if strings.TrimSpace(v) == "" {
			delete(out, k)
			continue
		}
		out[k] = v
	}
	return out
}

// sessionOverrideEnvEqual 两边键值完全一致时为真（用于跳过无变化的 Upsert，避免抬 updated_at）。
func sessionOverrideEnvEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// UpsertSessionOverrideEnv 将 session 级 env 覆盖 merge 写入 DB（非整表替换）。
// patch 中空串表示删除该键；未出现的键保留。归属按 owner_user_id。
func (s *Store) UpsertSessionOverrideEnv(ctx context.Context, ownerUserID, sessionID string, env map[string]string) error {
	ownerUserID = strings.TrimSpace(ownerUserID)
	sessionID = strings.TrimSpace(sessionID)
	if ownerUserID == "" || sessionID == "" {
		return errors.New("owner user id and session id are required")
	}
	existing, err := s.GetSessionOverrideEnv(ctx, ownerUserID, sessionID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		existing = map[string]string{}
	}
	merged := mergeSessionOverrideEnv(existing, env)
	if sessionOverrideEnvEqual(existing, merged) {
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	envJSON, err := json.Marshal(merged)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, `INSERT INTO session_overrides (session_id, owner_user_id, env_json, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (session_id) DO UPDATE SET env_json = excluded.env_json, updated_at = excluded.updated_at`,
		sessionID, ownerUserID, envJSON, now, now)
	return err
}

// EnsureSessionOverrideEnv 为会话建立 env 覆盖记录与 sessions 摘要行；归属按 owner_user_id。
// 新建或尚未选定工作空间时继承最近助手本尊的终端；没有则先写 docker 占位，创建助手后由客户端写入选定环境。
func (s *Store) EnsureSessionOverrideEnv(ctx context.Context, ownerUserID, sessionID string) error {
	ownerUserID = strings.TrimSpace(ownerUserID)
	sessionID = strings.TrimSpace(sessionID)
	if ownerUserID == "" || sessionID == "" {
		return errors.New("owner user id and session id are required")
	}
	device := "docker"
	label := "Linux"
	if latest, latestLabel, err := s.LatestChatWorkspaceDevice(ctx, ownerUserID); err == nil && strings.TrimSpace(latest) != "" {
		device = strings.TrimSpace(latest)
		label = strings.TrimSpace(latestLabel)
	}
	seedEnv := map[string]string{"WS_WORKSPACE_DEVICE": device}
	if label != "" {
		seedEnv["WS_WORKSPACE_DEVICE_LABEL"] = label
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	seed, err := json.Marshal(seedEnv)
	if err != nil {
		return err
	}
	if _, err := s.exec(ctx, `INSERT INTO session_overrides (session_id, owner_user_id, env_json, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (session_id) DO UPDATE SET updated_at = session_overrides.updated_at`,
		sessionID, ownerUserID, seed, now, now); err != nil {
		return err
	}
	if _, err := s.exec(ctx, `INSERT INTO sessions (id, owner_user_id, status, title, first_prompt, event_count, last_error, created_at, updated_at)
		VALUES ($1, $2, 'idle', '', '', 0, '', $3, $4)
		ON CONFLICT (id) DO UPDATE SET updated_at = sessions.updated_at`,
		sessionID, ownerUserID, now, now); err != nil {
		return err
	}
	// 已有会话 env 缺工作空间键时补上继承值，避免空串导致脚本/Agent 无法启动。
	env, err := s.GetSessionOverrideEnv(ctx, ownerUserID, sessionID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(env["WS_WORKSPACE_DEVICE"]) != "" {
		return nil
	}
	return s.UpsertSessionOverrideEnv(ctx, ownerUserID, sessionID, seedEnv)
}

// GetSessionOverrideEnv 从 DB 读取指定用户的 session 级 env 覆盖。
func (s *Store) GetSessionOverrideEnv(ctx context.Context, ownerUserID, sessionID string) (map[string]string, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	sessionID = strings.TrimSpace(sessionID)
	row := s.queryRow(ctx, `SELECT env_json FROM session_overrides WHERE session_id = $1 AND owner_user_id = $2`, sessionID, ownerUserID)
	var raw string
	if err := row.Scan(&raw); err != nil {
		return nil, err
	}
	env := map[string]string{}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &env); err != nil {
			return nil, err
		}
	}
	return env, nil
}

// FingerprintJSON 计算 JSON 值的 sha256 指纹，供配置快照去重。
func FingerprintJSON(value any) (string, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:]), nil
}

// fingerprintJSON 内部小写别名，保留给同包旧代码。
func fingerprintJSON(value any) (string, error) {
	return FingerprintJSON(value)
}

// marshalJSON 保留给同包其它文件使用。
func marshalJSON(value any) (string, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(body), nil
}
