package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// TouchUserActive 记录用户一次人工、渠道或外部 wake 活动。
func (s *Store) TouchUserActive(ctx context.Context, userID string, at time.Time) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}
	_, err := s.exec(ctx, `INSERT INTO user_activity (user_id, last_user_active_at) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET last_user_active_at = excluded.last_user_active_at`,
		userID, at.UTC().Format(time.RFC3339Nano))
	return err
}

// LastUserActive 返回用户最近一次活动时间；从未记录时 ok=false。
func (s *Store) LastUserActive(ctx context.Context, userID string) (time.Time, bool, error) {
	var raw string
	err := s.queryRow(ctx, `SELECT last_user_active_at FROM user_activity WHERE user_id = $1`,
		strings.TrimSpace(userID)).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, false, err
	}
	return t, true, nil
}
