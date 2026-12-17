package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// agent 概念已彻底移除：session 归属按 owner_user_id 单租户。
// 本文件仅保留 user/session 维度的归属校验工具。

// ErrSessionOwnerMismatch 客户端请求的归属与会话实际归属不一致。
var ErrSessionOwnerMismatch = errors.New("session owner mismatch")

// ResolveSessionOwnerUser 按 sessionId 解析归属用户。
// 真相源：session_overrides.owner_user_id → sessions.owner_user_id；均为空返回 sql.ErrNoRows。
func (s *Store) ResolveSessionOwnerUser(ctx context.Context, sessionID string) (string, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return "", sql.ErrNoRows
	}
	var owner string
	err := s.queryRow(ctx, `SELECT owner_user_id FROM session_overrides WHERE session_id = $1`, sessionID).Scan(&owner)
	switch {
	case err == nil:
		owner = strings.TrimSpace(owner)
		if owner == "" {
			break
		}
		return owner, nil
	case !errors.Is(err, sql.ErrNoRows):
		return "", err
	}
	err = s.queryRow(ctx, `SELECT owner_user_id FROM sessions WHERE id = $1`, sessionID).Scan(&owner)
	if err != nil {
		return "", err
	}
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return "", sql.ErrNoRows
	}
	return owner, nil
}

// SessionOwnedByUser 判断会话是否归属指定用户。
func (s *Store) SessionOwnedByUser(ctx context.Context, sessionID, userID string) (bool, error) {
	sessionID = strings.TrimSpace(sessionID)
	userID = strings.TrimSpace(userID)
	if sessionID == "" || userID == "" {
		return false, nil
	}
	owner, err := s.ResolveSessionOwnerUser(ctx, sessionID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return owner == userID, nil
}
