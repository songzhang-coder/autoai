package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// UserGitLabAccount 平台用户在插件 GitLab 上的账号与个人访问令牌。
type UserGitLabAccount struct {
	Username string
	UserID   int64
	Token    string
}

// GetUserGitLabAccount 读取用户的 GitLab 账号；没有记录时 ok=false。
func (s *Store) GetUserGitLabAccount(ctx context.Context, ownerUserID string) (UserGitLabAccount, bool, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" {
		return UserGitLabAccount{}, false, errors.New("owner_user_id is required")
	}
	var acc UserGitLabAccount
	err := s.queryRow(ctx, `SELECT username, gitlab_user_id, token FROM user_gitlab_accounts WHERE owner_user_id = $1`, ownerUserID).
		Scan(&acc.Username, &acc.UserID, &acc.Token)
	if errors.Is(err, sql.ErrNoRows) {
		return UserGitLabAccount{}, false, nil
	}
	if err != nil {
		return UserGitLabAccount{}, false, err
	}
	return acc, true, nil
}

// PutUserGitLabAccount 写入或覆盖用户的 GitLab 账号与令牌。
func (s *Store) PutUserGitLabAccount(ctx context.Context, ownerUserID string, acc UserGitLabAccount) error {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" || strings.TrimSpace(acc.Username) == "" || strings.TrimSpace(acc.Token) == "" || acc.UserID == 0 {
		return errors.New("owner_user_id, username, gitlab_user_id and token are required")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.exec(ctx, `INSERT INTO user_gitlab_accounts (owner_user_id, username, gitlab_user_id, token, updated_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (owner_user_id) DO UPDATE SET username = EXCLUDED.username, gitlab_user_id = EXCLUDED.gitlab_user_id,
			token = EXCLUDED.token, updated_at = EXCLUDED.updated_at`,
		ownerUserID, strings.TrimSpace(acc.Username), acc.UserID, strings.TrimSpace(acc.Token), now)
	return err
}

// DeleteUserGitLabAccount 删除用户的 GitLab 账号记录；没有记录时返回 nil。
func (s *Store) DeleteUserGitLabAccount(ctx context.Context, ownerUserID string) error {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" {
		return errors.New("owner_user_id is required")
	}
	_, err := s.exec(ctx, `DELETE FROM user_gitlab_accounts WHERE owner_user_id = $1`, ownerUserID)
	return err
}
