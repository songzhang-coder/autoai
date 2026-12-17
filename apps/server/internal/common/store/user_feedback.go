package store

import (
	"context"
	"errors"
	"strings"
	"time"
)

// UserFeedback 一条用户反馈。
type UserFeedback struct {
	ID          int64  `json:"id"`
	OwnerUserID string `json:"ownerUserId"`
	Category    string `json:"category"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	CreatedAt   string `json:"createdAt"`
}

// InsertUserFeedback 写入一条反馈，返回带 id 与 created_at 的行。
func (s *Store) InsertUserFeedback(ctx context.Context, ownerUserID, category, title, body string) (UserFeedback, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	category = strings.TrimSpace(category)
	title = strings.TrimSpace(title)
	body = strings.TrimSpace(body)
	if ownerUserID == "" || category == "" || title == "" || body == "" {
		return UserFeedback{}, errors.New("owner_user_id, category, title and body are required")
	}
	var row UserFeedback
	var created time.Time
	err := s.queryRow(ctx, `INSERT INTO user_feedback (owner_user_id, category, title, body)
		VALUES ($1, $2, $3, $4)
		RETURNING id, owner_user_id, category, title, body, created_at`,
		ownerUserID, category, title, body,
	).Scan(&row.ID, &row.OwnerUserID, &row.Category, &row.Title, &row.Body, &created)
	if err != nil {
		return UserFeedback{}, err
	}
	row.CreatedAt = created.UTC().Format(time.RFC3339Nano)
	return row, nil
}

// ListUserFeedback 当前用户最近的反馈，按时间倒序，最多 limit 条（limit≤0 时默认 20）。
func (s *Store) ListUserFeedback(ctx context.Context, ownerUserID string, limit int) ([]UserFeedback, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" {
		return nil, errors.New("owner_user_id is required")
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	rows, err := s.query(ctx, `SELECT id, owner_user_id, category, title, body, created_at
		FROM user_feedback WHERE owner_user_id = $1
		ORDER BY created_at DESC LIMIT $2`, ownerUserID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserFeedback
	for rows.Next() {
		var row UserFeedback
		var created time.Time
		if err := rows.Scan(&row.ID, &row.OwnerUserID, &row.Category, &row.Title, &row.Body, &created); err != nil {
			return nil, err
		}
		row.CreatedAt = created.UTC().Format(time.RFC3339Nano)
		out = append(out, row)
	}
	return out, rows.Err()
}
