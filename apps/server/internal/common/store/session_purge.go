package store

import (
	"context"
	"strings"
)

// PurgeSessionAssociations 删除与 session 关联的全部 DB 行（幂等，无记录时不报错）。
// 归属按 owner_user_id 校验，避免串删他人会话。
func (s *Store) PurgeSessionAssociations(ctx context.Context, ownerUserID, sessionID string) error {
	ownerUserID = strings.TrimSpace(ownerUserID)
	sessionID = strings.TrimSpace(sessionID)
	if ownerUserID == "" || sessionID == "" {
		return nil
	}
	tx, err := s.beginTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmts := []struct {
		query string
		args  []any
	}{
		{`DELETE FROM session_code_changes WHERE session_id = $1 AND owner_user_id = $2`, []any{sessionID, ownerUserID}},
		// 按 session_id 整段清；勿对 payload 做 jsonb 全表/大段扫描。
		{`DELETE FROM session_events WHERE session_id = $1`, []any{sessionID}},
		{`DELETE FROM bot_im_messages WHERE session_id = $1`, []any{sessionID}},
		{`DELETE FROM bot_im_sync WHERE session_id = $1`, []any{sessionID}},
		{`DELETE FROM session_overrides WHERE session_id = $1 AND owner_user_id = $2`, []any{sessionID, ownerUserID}},
		{`DELETE FROM session_storage WHERE session_id = $1 AND owner_user_id = $2`, []any{sessionID, ownerUserID}},
		{`DELETE FROM sessions WHERE id = $1 AND owner_user_id = $2`, []any{sessionID, ownerUserID}},
	}
	for _, stmt := range stmts {
		if _, err := s.execTx(ctx, tx, stmt.query, stmt.args...); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	forgetReplayPlan(sessionID)
	return nil
}
