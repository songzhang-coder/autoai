package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// GetSessionContextUsage 读会话当前 Context Usage 状态（最后一轮真实占用）。
func (s *Store) GetSessionContextUsage(ctx context.Context, sessionID string) (map[string]any, error) {
	if s == nil {
		return nil, errors.New("store is not initialized")
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, errors.New("session context usage requires session id")
	}
	var raw sql.NullString
	err := s.queryRow(ctx, `SELECT context_usage::text FROM sessions WHERE id = $1`, sessionID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !raw.Valid || strings.TrimSpace(raw.String) == "" || raw.String == "null" {
		return nil, nil
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw.String), &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// UpsertSessionContextUsage 写入会话当前 Context Usage 状态。usage 为 nil 时清空。
func (s *Store) UpsertSessionContextUsage(ctx context.Context, sessionID string, usage map[string]any) error {
	if s == nil {
		return errors.New("store is not initialized")
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return errors.New("session context usage requires session id")
	}
	updatedAt := time.Now().UTC().Format(time.RFC3339Nano)
	if usage == nil {
		_, err := s.exec(ctx, `UPDATE sessions SET context_usage = NULL, updated_at = $2 WHERE id = $1`,
			sessionID, updatedAt)
		return err
	}
	body, err := json.Marshal(usage)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, `UPDATE sessions SET context_usage = $2::jsonb, updated_at = $3 WHERE id = $1`,
		sessionID, string(body), updatedAt)
	return err
}
