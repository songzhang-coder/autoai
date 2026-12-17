package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// SessionWorkStats 长任务状态快照：文件变更、token、耗时。
// 回合进行中写入 session_code_changes；列表只读这份落盘，不在查询时重算。
type SessionWorkStats struct {
	Paths            []string `json:"paths"`
	Additions        int      `json:"additions,omitempty"`
	Deletions        int      `json:"deletions,omitempty"`
	ToolCount        int      `json:"toolCount,omitempty"`
	TotalTokens      int      `json:"totalTokens,omitempty"`
	InputTokens      int      `json:"inputTokens,omitempty"`
	OutputTokens     int      `json:"outputTokens,omitempty"`
	ActiveDurationMs int      `json:"activeDurationMs,omitempty"`
}

// SessionCodeChanges 兼容旧名：文件变更字段。
type SessionCodeChanges = SessionWorkStats

// GetSessionWorkStats 读取会话长任务状态快照；无记录时返回空。
func (s *Store) GetSessionWorkStats(ctx context.Context, ownerUserID, sessionID string) (SessionWorkStats, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	sessionID = strings.TrimSpace(sessionID)
	if ownerUserID == "" || sessionID == "" {
		return SessionWorkStats{}, errors.New("owner user id and session id are required")
	}
	var raw []byte
	err := s.queryRow(ctx, `SELECT payload_json FROM session_code_changes
		WHERE session_id = $1 AND owner_user_id = $2`, sessionID, ownerUserID).Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return SessionWorkStats{Paths: []string{}}, nil
		}
		return SessionWorkStats{}, err
	}
	return decodeSessionWorkStats(raw), nil
}

// GetSessionCodeChanges 兼容旧调用。
func (s *Store) GetSessionCodeChanges(ctx context.Context, ownerUserID, sessionID string) (SessionWorkStats, error) {
	return s.GetSessionWorkStats(ctx, ownerUserID, sessionID)
}

// GetSessionCodeChangePaths 读取会话已记录的改动文件路径；无记录时返回空切片。
func (s *Store) GetSessionCodeChangePaths(ctx context.Context, ownerUserID, sessionID string) ([]string, error) {
	got, err := s.GetSessionWorkStats(ctx, ownerUserID, sessionID)
	if err != nil {
		return nil, err
	}
	return got.Paths, nil
}

// ListSessionWorkStatsByIDs 按会话批量读取已落盘的长任务状态。
func (s *Store) ListSessionWorkStatsByIDs(ctx context.Context, ownerUserID string, sessionIDs []string) (map[string]SessionWorkStats, error) {
	out := map[string]SessionWorkStats{}
	ownerUserID = strings.TrimSpace(ownerUserID)
	ids := uniqueNonEmpty(sessionIDs)
	if s == nil || ownerUserID == "" || len(ids) == 0 {
		return out, nil
	}
	placeholders := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids)+1)
	args = append(args, ownerUserID)
	for _, id := range ids {
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)+1))
		args = append(args, id)
	}
	rows, err := s.query(ctx, `SELECT session_id, payload_json FROM session_code_changes
		WHERE owner_user_id = $1 AND session_id IN (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sessionID string
		var raw []byte
		if err := rows.Scan(&sessionID, &raw); err != nil {
			return nil, err
		}
		out[sessionID] = decodeSessionWorkStats(raw)
	}
	return out, rows.Err()
}

// UpsertSessionWorkStats 整表替换会话长任务状态快照。
func (s *Store) UpsertSessionWorkStats(ctx context.Context, ownerUserID, sessionID string, stats SessionWorkStats) error {
	ownerUserID = strings.TrimSpace(ownerUserID)
	sessionID = strings.TrimSpace(sessionID)
	if ownerUserID == "" || sessionID == "" {
		return errors.New("owner user id and session id are required")
	}
	clean := normalizeSessionWorkStats(stats)
	body, err := json.Marshal(clean)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.exec(ctx, `INSERT INTO session_code_changes (session_id, owner_user_id, payload_json, updated_at)
		VALUES ($1, $2, $3::jsonb, $4)
		ON CONFLICT (owner_user_id, session_id) DO UPDATE SET
			payload_json = excluded.payload_json,
			updated_at = excluded.updated_at`,
		sessionID, ownerUserID, body, now)
	return err
}

// UpsertSessionCodeChanges 兼容旧调用。
func (s *Store) UpsertSessionCodeChanges(ctx context.Context, ownerUserID, sessionID string, changes SessionWorkStats) error {
	return s.UpsertSessionWorkStats(ctx, ownerUserID, sessionID, changes)
}

// UpsertSessionCodeChangePaths 整表替换路径列表（保留用量与工具次数）。
func (s *Store) UpsertSessionCodeChangePaths(ctx context.Context, ownerUserID, sessionID string, paths []string) error {
	cur, err := s.GetSessionWorkStats(ctx, ownerUserID, sessionID)
	if err != nil {
		return err
	}
	cur.Paths = paths
	return s.UpsertSessionWorkStats(ctx, ownerUserID, sessionID, cur)
}

// PatchSessionWorkUsage 写入会话累计 token / 耗时（turn.terminal 投影）。
func (s *Store) PatchSessionWorkUsage(ctx context.Context, ownerUserID, sessionID string, usage SessionWorkStats) error {
	cur, err := s.GetSessionWorkStats(ctx, ownerUserID, sessionID)
	if err != nil {
		return err
	}
	if usage.TotalTokens > 0 {
		cur.TotalTokens = usage.TotalTokens
	}
	if usage.InputTokens > 0 {
		cur.InputTokens = usage.InputTokens
	}
	if usage.OutputTokens > 0 {
		cur.OutputTokens = usage.OutputTokens
	}
	if usage.ActiveDurationMs > 0 {
		cur.ActiveDurationMs = usage.ActiveDurationMs
	}
	return s.UpsertSessionWorkStats(ctx, ownerUserID, sessionID, cur)
}

// PatchSessionWorkToolCount 写入工具次数累计（调用方已去重）。
func (s *Store) PatchSessionWorkToolCount(ctx context.Context, ownerUserID, sessionID string, toolCount int) error {
	cur, err := s.GetSessionWorkStats(ctx, ownerUserID, sessionID)
	if err != nil {
		return err
	}
	if toolCount < cur.ToolCount {
		return nil
	}
	cur.ToolCount = toolCount
	return s.UpsertSessionWorkStats(ctx, ownerUserID, sessionID, cur)
}

func decodeSessionWorkStats(raw []byte) SessionWorkStats {
	out := SessionWorkStats{Paths: []string{}}
	if len(raw) == 0 {
		return out
	}
	var payload SessionWorkStats
	if err := json.Unmarshal(raw, &payload); err != nil {
		return out
	}
	return normalizeSessionWorkStats(payload)
}

func normalizeSessionWorkStats(in SessionWorkStats) SessionWorkStats {
	return SessionWorkStats{
		Paths:            uniquePaths(in.Paths),
		Additions:        maxInt(in.Additions, 0),
		Deletions:        maxInt(in.Deletions, 0),
		ToolCount:        maxInt(in.ToolCount, 0),
		TotalTokens:      maxInt(in.TotalTokens, 0),
		InputTokens:      maxInt(in.InputTokens, 0),
		OutputTokens:     maxInt(in.OutputTokens, 0),
		ActiveDurationMs: maxInt(in.ActiveDurationMs, 0),
	}
}

func uniquePaths(paths []string) []string {
	out := make([]string, 0, len(paths))
	seen := map[string]struct{}{}
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		out = append(out, path)
	}
	return out
}

func maxInt(v, floor int) int {
	if v < floor {
		return floor
	}
	return v
}

// uniqueNonEmpty 去空白、去重，保持首次出现顺序。
func uniqueNonEmpty(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := map[string]struct{}{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
