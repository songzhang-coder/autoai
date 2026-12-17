package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// DeskPublishBinding 用户+bot+物理机上的看板预览口。
type DeskPublishBinding struct {
	UserID string
	BotID  string
	NodeID string
	Port   int
}

func normalizeDeskPublishKey(userID, botID, nodeID string) (string, string, string, error) {
	userID = strings.TrimSpace(userID)
	botID = strings.TrimSpace(botID)
	nodeID = strings.TrimSpace(nodeID)
	if userID == "" || botID == "" || nodeID == "" {
		return "", "", "", fmt.Errorf("user_id, bot_id, node_id required")
	}
	return userID, botID, nodeID, nil
}

// GetDeskPublishPort 读已有绑定；无行时 ok=false。
func (s *Store) GetDeskPublishPort(ctx context.Context, userID, botID, nodeID string) (int, bool, error) {
	userID, botID, nodeID, err := normalizeDeskPublishKey(userID, botID, nodeID)
	if err != nil {
		return 0, false, err
	}
	var port int
	err = s.queryRow(ctx, `SELECT port FROM desk_publish_bindings
		WHERE user_id = $1 AND bot_id = $2 AND node_id = $3`,
		userID, botID, nodeID).Scan(&port)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return port, true, nil
}

// ListDeskPublishPortsOnNode 该物理机上已占用的预览口。
func (s *Store) ListDeskPublishPortsOnNode(ctx context.Context, nodeID string) (map[int]struct{}, error) {
	nodeID = strings.TrimSpace(nodeID)
	out := map[int]struct{}{}
	if nodeID == "" {
		return out, nil
	}
	rows, err := s.query(ctx, `SELECT port FROM desk_publish_bindings WHERE node_id = $1`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p int
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		if p > 0 {
			out[p] = struct{}{}
		}
	}
	return out, rows.Err()
}

// ListDeskPublishPortsForUserNode 该用户在该机上已申请的全部预览口（按 port 升序）。
func (s *Store) ListDeskPublishPortsForUserNode(ctx context.Context, userID, nodeID string) ([]int, error) {
	userID = strings.TrimSpace(userID)
	nodeID = strings.TrimSpace(nodeID)
	if userID == "" || nodeID == "" {
		return nil, nil
	}
	rows, err := s.query(ctx, `SELECT DISTINCT port FROM desk_publish_bindings
		WHERE user_id = $1 AND node_id = $2 ORDER BY port`, userID, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var p int
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		if p > 0 {
			out = append(out, p)
		}
	}
	return out, rows.Err()
}

// EnsureDeskPublishPort 新建 bot 申请口：有则返回；无则 allocate 后插入。撞 node+port 唯一约束时重试。
func (s *Store) EnsureDeskPublishPort(ctx context.Context, userID, botID, nodeID string, allocate func() (int, error)) (int, error) {
	userID, botID, nodeID, err := normalizeDeskPublishKey(userID, botID, nodeID)
	if err != nil {
		return 0, err
	}
	if port, ok, err := s.GetDeskPublishPort(ctx, userID, botID, nodeID); err != nil {
		return 0, err
	} else if ok {
		return port, nil
	}
	if allocate == nil {
		return 0, fmt.Errorf("allocate required")
	}
	const maxAttempts = 16
	var lastErr error
	for i := 0; i < maxAttempts; i++ {
		port, err := allocate()
		if err != nil {
			return 0, err
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		_, err = s.exec(ctx, `INSERT INTO desk_publish_bindings (user_id, bot_id, node_id, port, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $5)`,
			userID, botID, nodeID, port, now)
		if err == nil {
			return port, nil
		}
		lastErr = err
		// 主键已存在：并发插入，读回
		if port2, ok, gerr := s.GetDeskPublishPort(ctx, userID, botID, nodeID); gerr == nil && ok {
			return port2, nil
		}
		// UNIQUE(node_id, port) 冲突：换口再试
		if !isUniqueViolation(err) {
			return 0, err
		}
	}
	if lastErr != nil {
		return 0, lastErr
	}
	return 0, fmt.Errorf("ensure desk publish port exhausted")
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") ||
		strings.Contains(msg, "duplicate") ||
		strings.Contains(msg, "23505")
}
