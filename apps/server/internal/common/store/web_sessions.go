package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// WebSessionRecord 持久化的网页登录态（Cookie ws_auth）。
type WebSessionRecord struct {
	Token     string
	UserID    string
	Provider  string
	ExpiresAt time.Time
}

// UpsertWebSession 写入或刷新一条登录态。
func (s *Store) UpsertWebSession(ctx context.Context, rec WebSessionRecord) error {
	if s == nil {
		return sql.ErrConnDone
	}
	token := strings.TrimSpace(rec.Token)
	userID := strings.TrimSpace(rec.UserID)
	if token == "" || userID == "" {
		return fmt.Errorf("web session token and user_id are required")
	}
	_, err := s.exec(ctx, `INSERT INTO web_sessions (token, user_id, provider, expires_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT (token) DO UPDATE SET
	user_id = EXCLUDED.user_id,
	provider = EXCLUDED.provider,
	expires_at = EXCLUDED.expires_at`,
		token, userID, strings.TrimSpace(rec.Provider), rec.ExpiresAt.UTC())
	return err
}

// GetWebSession 按 token 读取未过期登录态；过期则删除并返回 ok=false。
func (s *Store) GetWebSession(ctx context.Context, token string) (WebSessionRecord, bool, error) {
	if s == nil {
		return WebSessionRecord{}, false, nil
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return WebSessionRecord{}, false, nil
	}
	var rec WebSessionRecord
	err := s.queryRow(ctx, `SELECT token, user_id, provider, expires_at FROM web_sessions WHERE token = $1`, token).
		Scan(&rec.Token, &rec.UserID, &rec.Provider, &rec.ExpiresAt)
	if err == sql.ErrNoRows {
		return WebSessionRecord{}, false, nil
	}
	if err != nil {
		return WebSessionRecord{}, false, err
	}
	if time.Now().After(rec.ExpiresAt) {
		_ = s.DeleteWebSession(ctx, token)
		return WebSessionRecord{}, false, nil
	}
	return rec, true, nil
}

// DeleteWebSession 删除登录态。
func (s *Store) DeleteWebSession(ctx context.Context, token string) error {
	if s == nil {
		return nil
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil
	}
	_, err := s.exec(ctx, `DELETE FROM web_sessions WHERE token = $1`, token)
	return err
}
