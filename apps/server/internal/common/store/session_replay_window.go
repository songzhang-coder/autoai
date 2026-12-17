package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"sync"
)

// 回放时间游标：first_seen created_at + 该槽最终行 id，与 index 无关。
const replayTimeCursorSep = "|"

// 回放窗口定位：v4 权威终态是 item.completed / item.removed；run 与 index 在 payload_json。
// 下标先按数字校验再转换，脏数据只会被跳过，不会让整条查询报错。
const (
	deltaRunExpr   = `COALESCE(NULLIF(payload_json #>> '{runId}', ''), 'main')`
	deltaIndexExpr = `(CASE WHEN (payload_json #>> '{data,index}') ~ '^[0-9]+$'
		THEN (payload_json #>> '{data,index}')::int END)`
	// 与 idx_session_events_item_completed_slot 的偏索引谓词一致，按下标查找才能点查。
	deltaIndexNumericFilter = `(payload_json #>> '{data,index}') ~ '^[0-9]+$'`
	deltaMainRunFilter      = deltaRunExpr + ` = 'main'`
	// 兼容旧会话：仍可读 conversation.delta 的 action 字段（仅 rebuild 路径用）。
	deltaActionExpr = `COALESCE(payload_json #>> '{data,action}', '')`
)

// replayPlan 是一次回放页的固定前置：能否按下标直读、主时间线消息条数。
type replayPlan struct {
	needsRebuild bool
	messageCount int
}

// replayPlanCache 按会话缓存前置结论；事件写入时作废，切换会话时命中。
const replayPlanCacheLimit = 4096

var (
	replayPlanMu    sync.RWMutex
	replayPlanCache = map[string]replayPlan{}
)

func cachedReplayPlan(sessionID string) (replayPlan, bool) {
	replayPlanMu.RLock()
	defer replayPlanMu.RUnlock()
	plan, ok := replayPlanCache[sessionID]
	return plan, ok
}

func rememberReplayPlan(sessionID string, plan replayPlan) {
	replayPlanMu.Lock()
	defer replayPlanMu.Unlock()
	if len(replayPlanCache) >= replayPlanCacheLimit {
		replayPlanCache = map[string]replayPlan{}
	}
	replayPlanCache[sessionID] = plan
}

// forgetReplayPlan 作废某会话的前置结论：该会话新写了事件。
func forgetReplayPlan(sessionID string) {
	replayPlanMu.Lock()
	defer replayPlanMu.Unlock()
	delete(replayPlanCache, sessionID)
}

// MaxMainSessionDeltaIndex 主时间线最大消息下标；没有消息返回 -1。
func (s *Store) MaxMainSessionDeltaIndex(ctx context.Context, sessionID string) (int, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return -1, errors.New("session id is required")
	}
	var max *int
	// ORDER BY index DESC LIMIT 1 走 item_completed_slot 倒序，避免 MAX 全表堆扫。
	err := s.queryRow(ctx, `SELECT `+deltaIndexExpr+`
		FROM session_events
		WHERE session_id = $1 AND event_type = 'item.completed' AND `+deltaMainRunFilter+`
		  AND `+deltaIndexNumericFilter+`
		ORDER BY `+deltaIndexExpr+` DESC
		LIMIT 1`, sessionID).Scan(&max)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && max == nil) {
		return -1, nil
	}
	if err != nil {
		return -1, err
	}
	return *max, nil
}

// HasMainSessionDeltaBefore 主时间线是否还有下标更小的消息（给 hasMore）。
func (s *Store) HasMainSessionDeltaBefore(ctx context.Context, sessionID string, index int) (bool, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" || index <= 0 {
		return false, nil
	}
	var ok bool
	err := s.queryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM session_events
		WHERE session_id = $1 AND event_type = 'item.completed' AND `+deltaMainRunFilter+`
		  AND `+deltaIndexExpr+` IS NOT NULL AND `+deltaIndexExpr+` < $2
	)`, sessionID, index).Scan(&ok)
	return ok, err
}

// SessionReplayPlan 读回放前置：会话是否只能走全量重建，以及主时间线消息条数。
func (s *Store) SessionReplayPlan(ctx context.Context, sessionID string) (replayPlan, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return replayPlan{}, errors.New("session id is required")
	}
	if plan, ok := cachedReplayPlan(sessionID); ok {
		return plan, nil
	}
	var plan replayPlan
	var minIndex, maxIndex int
	err := s.queryRow(ctx, `WITH written AS (
			SELECT `+deltaIndexExpr+` AS idx
			FROM session_events
			WHERE session_id = $1 AND event_type = 'item.completed' AND `+deltaMainRunFilter+`
			  AND `+deltaIndexExpr+` IS NOT NULL
		)
		SELECT
			(SELECT COUNT(DISTINCT idx) FROM written),
			COALESCE((SELECT MIN(idx) FROM written), 0),
			COALESCE((SELECT MAX(idx) FROM written), -1),
			EXISTS (
				SELECT 1 FROM session_events
				WHERE session_id = $1 AND event_type = 'item.removed' AND `+deltaMainRunFilter+`
			)
			OR EXISTS (SELECT 1 FROM written GROUP BY idx HAVING COUNT(*) > 1)`,
		sessionID).Scan(&plan.messageCount, &minIndex, &maxIndex, &plan.needsRebuild)
	if err != nil {
		return replayPlan{}, err
	}
	if minIndex != 0 || maxIndex+1 != plan.messageCount {
		plan.needsRebuild = true
	}
	rememberReplayPlan(sessionID, plan)
	return plan, nil
}

// replayDeltaRow 是回放窗口里的一行：下标 + 定位先后 + payload。
type replayDeltaRow struct {
	Index     int
	Payload   string
	CreatedAt string
	ID        string
}

// ListMainSessionDeltaRange 主时间线取下标落在 [startIndex, endIndex) 的最终 item.completed。
func (s *Store) ListMainSessionDeltaRange(ctx context.Context, sessionID string, startIndex, endIndex int) ([]replayDeltaRow, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, errors.New("session id is required")
	}
	if endIndex <= startIndex {
		return nil, nil
	}
	rows, err := s.query(ctx, `SELECT `+deltaIndexExpr+` AS idx, payload_json, created_at, id
		FROM session_events
		WHERE session_id = $1 AND event_type = 'item.completed'
		  AND `+deltaMainRunFilter+`
		  AND `+deltaIndexExpr+` >= $2 AND `+deltaIndexExpr+` < $3
		ORDER BY idx ASC
		LIMIT $4`, sessionID, startIndex, endIndex, endIndex-startIndex+4)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]replayDeltaRow, 0, endIndex-startIndex)
	for rows.Next() {
		var row replayDeltaRow
		if err := rows.Scan(&row.Index, &row.Payload, &row.CreatedAt, &row.ID); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func encodeReplayTimeCursor(sortAt, id string) string {
	sortAt = strings.TrimSpace(sortAt)
	id = strings.TrimSpace(id)
	if sortAt == "" || id == "" {
		return ""
	}
	return sortAt + replayTimeCursorSep + id
}

func parseReplayTimeCursor(raw string) (sortAt, id string, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", false
	}
	if _, err := strconv.Atoi(raw); err == nil {
		return "", "", false
	}
	i := strings.LastIndex(raw, replayTimeCursorSep)
	if i <= 0 || i >= len(raw)-1 {
		return "", "", false
	}
	return raw[:i], raw[i+1:], true
}

// CountMainSessionDeltaSlots 主时间线最终消息槽位数（每个 index 一格，已撤回的不算）。
func (s *Store) CountMainSessionDeltaSlots(ctx context.Context, sessionID string) (int, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return 0, errors.New("session id is required")
	}
	var n int
	err := s.queryRow(ctx, `SELECT COUNT(*) FROM session_events
		WHERE session_id = $1 AND event_type = 'item.completed'
		  AND `+deltaMainRunFilter+`
		  AND `+deltaIndexExpr+` IS NOT NULL`, sessionID).Scan(&n)
	return n, err
}

// 列表摘要只拼最小 item.completed：工具名 + 标题短入参 + 短正文，不回传结果/截图等大字段。
const replaySummaryToolInputExpr = `(
	SELECT COALESCE(jsonb_object_agg(si.key, si.val), '{}'::jsonb)
	FROM (
		SELECT key,
			CASE
				WHEN jsonb_typeof(value) = 'string' THEN to_jsonb(left(value#>>'{}', 160))
				WHEN key = ANY (ARRAY['args','files']) AND jsonb_typeof(value) = 'array' THEN (
					SELECT COALESCE(jsonb_agg(to_jsonb(left(elem#>>'{}', 80))), '[]'::jsonb)
					FROM (
						SELECT elem FROM jsonb_array_elements(value) elem
						WHERE jsonb_typeof(elem) = 'string'
						LIMIT 8
					) xs
				)
				ELSE NULL
			END AS val
		FROM jsonb_each(CASE WHEN jsonb_typeof(c->'input') = 'object' THEN c->'input' ELSE '{}'::jsonb END)
		WHERE key = ANY (ARRAY[
			'reason','action','title','nodeId','command','pattern','file_path','path',
			'prompt','description','query','url','skill','args','files'
		])
	) si
	WHERE si.val IS NOT NULL
)`

const replaySummaryPayloadExpr = `jsonb_build_object(
		'type', 'item.completed',
		'kind', 'delta',
		'runId', COALESCE(NULLIF(e.payload_json #>> '{runId}', ''), 'main'),
		'turnId', COALESCE(e.payload_json #>> '{turnId}', ''),
		'agent_name', COALESCE(e.payload_json #>> '{agent_name}', ''),
		'data', jsonb_build_object(
			'index', (CASE WHEN (e.payload_json #>> '{data,index}') ~ '^[0-9]+$'
				THEN (e.payload_json #>> '{data,index}')::int END),
			'itemKind', e.payload_json #>> '{data,itemKind}',
			'scheduledTrigger', e.payload_json #> '{data,scheduledTrigger}',
			'beat', e.payload_json #>> '{data,beat}',
			'message', jsonb_build_object(
				'type', COALESCE(e.payload_json #>> '{data,message,type}', e.payload_json #>> '{data,itemKind}'),
				'message', jsonb_build_object(
					'role', COALESCE(e.payload_json #>> '{data,message,message,role}', e.payload_json #>> '{data,itemKind}'),
					'content', COALESCE((
						SELECT jsonb_agg(
							CASE c->>'type'
								WHEN 'tool_use' THEN jsonb_build_object(
									'type','tool_use',
									'id',c->'id',
									'name',c->'name',
									'title',c->'title',
									'startedAt',c->'startedAt',
									'input', ` + replaySummaryToolInputExpr + `
								)
								WHEN 'tool_result' THEN jsonb_build_object(
									'type','tool_result',
									'tool_use_id',c->'tool_use_id',
									'is_error',c->'is_error',
									'durationMs',c->'durationMs'
								)
								WHEN 'text' THEN jsonb_build_object('type','text','text', left(COALESCE(c->>'text',''), 800))
								WHEN 'thinking' THEN jsonb_build_object('type','thinking','thinking','')
								ELSE jsonb_build_object('type', COALESCE(c->>'type',''))
							END
							ORDER BY ord
						)
						FROM jsonb_array_elements(
							COALESCE(e.payload_json #> '{data,message,message,content}', '[]'::jsonb)
						) WITH ORDINALITY AS t(c, ord)
					), '[]'::jsonb)
				)
			)
		)
	)`

// ListMainSessionDeltaPageByTime 按 item.completed 墙钟取一页；走 session+created_at 偏索引，LIMIT 直取。
// summary 为真时在 SQL 投影轻量 payload（仍带 beat / scheduledTrigger，供岗位轨识别醒来），展开详情走 full 原文。
func (s *Store) ListMainSessionDeltaPageByTime(
	ctx context.Context,
	sessionID string,
	limit int,
	before, after, from string,
	summary bool,
) (rows []replayDeltaRow, hasMore bool, nextBefore, nextAfter string, err error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, false, "", "", errors.New("session id is required")
	}
	if limit <= 0 {
		limit = defaultSessionReplayMessageLimit
	}
	beforeAt, beforeID, hasBefore := parseReplayTimeCursor(before)
	afterAt, afterID, hasAfter := parseReplayTimeCursor(after)
	fromAt, fromID, hasFrom := parseReplayTimeCursor(from)
	if hasBefore && hasAfter {
		return nil, false, "", "", errors.New("compacted replay accepts before or after, not both")
	}
	if hasFrom && hasAfter {
		return nil, false, "", "", errors.New("compacted replay accepts from or after, not both")
	}

	// 绝大多数会话没有 item.removed；相关子查询会毁掉 created_at 倒序索引，先探一下再决定。
	var hasRemoved bool
	if err := s.queryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM session_events
		WHERE session_id = $1 AND event_type = 'item.removed' LIMIT 1
	)`, sessionID).Scan(&hasRemoved); err != nil {
		return nil, false, "", "", err
	}
	removeFilter := ""
	if hasRemoved {
		removeFilter = `
		  AND NOT EXISTS (
			SELECT 1 FROM session_events r
			WHERE r.session_id = e.session_id AND r.event_type = 'item.removed'
			  AND COALESCE(NULLIF(r.payload_json #>> '{runId}', ''), 'main') = COALESCE(NULLIF(e.payload_json #>> '{runId}', ''), 'main')
			  AND (CASE WHEN (r.payload_json #>> '{data,index}') ~ '^[0-9]+$'
			            THEN (r.payload_json #>> '{data,index}')::int END)
			    = (CASE WHEN (e.payload_json #>> '{data,index}') ~ '^[0-9]+$'
			            THEN (e.payload_json #>> '{data,index}')::int END)
			  AND (r.created_at > e.created_at OR (r.created_at = e.created_at AND r.id > e.id))
		)`
	}
	// WHERE 条件与 idx_session_events_item_completed_time 偏索引谓词对齐，才能 Index Scan + LIMIT。
	baseFrom := `FROM session_events e
		WHERE e.session_id = $1 AND e.event_type = 'item.completed'
		  AND COALESCE(NULLIF(e.payload_json #>> '{runId}', ''), 'main') = 'main'` + removeFilter
	payloadExpr := `e.payload_json`
	if summary {
		payloadExpr = replaySummaryPayloadExpr
	}
	selectCols := `SELECT (CASE WHEN (e.payload_json #>> '{data,index}') ~ '^[0-9]+$'
		THEN (e.payload_json #>> '{data,index}')::int END) AS idx, ` + payloadExpr + ` AS payload_json, e.created_at, e.id `

	fetch := limit + 1
	var (
		q    string
		args []any
	)
	switch {
	case hasFrom && hasBefore:
		q = selectCols + baseFrom + `
			AND (e.created_at > $2 OR (e.created_at = $2 AND e.id >= $3))
			AND (e.created_at < $4 OR (e.created_at = $4 AND e.id < $5))
			ORDER BY e.created_at ASC, e.id ASC
			LIMIT $6`
		args = []any{sessionID, fromAt, fromID, beforeAt, beforeID, fetch}
	case hasFrom:
		q = selectCols + baseFrom + `
			AND (e.created_at > $2 OR (e.created_at = $2 AND e.id >= $3))
			ORDER BY e.created_at ASC, e.id ASC
			LIMIT $4`
		args = []any{sessionID, fromAt, fromID, fetch}
	case hasBefore:
		q = selectCols + baseFrom + `
			AND (e.created_at < $2 OR (e.created_at = $2 AND e.id < $3))
			ORDER BY e.created_at DESC, e.id DESC
			LIMIT $4`
		args = []any{sessionID, beforeAt, beforeID, fetch}
	case hasAfter:
		q = selectCols + baseFrom + `
			AND (e.created_at > $2 OR (e.created_at = $2 AND e.id > $3))
			ORDER BY e.created_at ASC, e.id ASC
			LIMIT $4`
		args = []any{sessionID, afterAt, afterID, fetch}
	default:
		q = selectCols + baseFrom + `
			ORDER BY e.created_at DESC, e.id DESC
			LIMIT $2`
		args = []any{sessionID, fetch}
	}

	rs, err := s.query(ctx, q, args...)
	if err != nil {
		return nil, false, "", "", err
	}
	defer rs.Close()
	out := make([]replayDeltaRow, 0, fetch)
	for rs.Next() {
		var row replayDeltaRow
		if err := rs.Scan(&row.Index, &row.Payload, &row.CreatedAt, &row.ID); err != nil {
			return nil, false, "", "", err
		}
		out = append(out, row)
	}
	if err := rs.Err(); err != nil {
		return nil, false, "", "", err
	}
	hasMore = len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	if !hasAfter && !hasFrom {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	if len(out) == 0 {
		return out, false, "", "", nil
	}
	nextBefore = encodeReplayTimeCursor(out[0].CreatedAt, out[0].ID)
	nextAfter = encodeReplayTimeCursor(out[len(out)-1].CreatedAt, out[len(out)-1].ID)
	return out, hasMore, nextBefore, nextAfter, nil
}

// LatestReplayRows 每个下标只留最后写入的一行，保持下标升序。
func LatestReplayRows(rows []replayDeltaRow) []replayDeltaRow {
	out := make([]replayDeltaRow, 0, len(rows))
	byIndex := make(map[int]int, len(rows))
	for _, row := range rows {
		at, seen := byIndex[row.Index]
		if !seen {
			byIndex[row.Index] = len(out)
			out = append(out, row)
			continue
		}
		if laterReplayRow(row, out[at]) {
			out[at] = row
		}
	}
	return out
}

func laterReplayRow(a, b replayDeltaRow) bool {
	if a.CreatedAt != b.CreatedAt {
		return a.CreatedAt > b.CreatedAt
	}
	return a.ID > b.ID
}

// ListRecentTurnBoundaryPayloads 该会话最近的回合边界事件（turn.terminal / session.meta）payload。
func (s *Store) ListRecentTurnBoundaryPayloads(ctx context.Context, sessionID string, limit int) ([]string, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, errors.New("session id is required")
	}
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.query(ctx, `SELECT payload_json FROM session_events
		WHERE session_id = $1 AND event_type IN ('turn.terminal', 'session.meta')
		ORDER BY created_at DESC, id DESC LIMIT $2`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0, limit)
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		out = append(out, payload)
	}
	return out, rows.Err()
}

// CountSessionEvents 该会话的事件总数，供回放响应的 rawEventCount 诊断字段。
func (s *Store) CountSessionEvents(ctx context.Context, sessionID string) (int, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return 0, errors.New("session id is required")
	}
	var total int
	err := s.queryRow(ctx, `SELECT COUNT(*) FROM session_events WHERE session_id = $1`, sessionID).Scan(&total)
	return total, err
}
