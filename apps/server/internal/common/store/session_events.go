package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"autoai/agent/internal/common/tooltitle"
	"autoai/agent/internal/common/wsx"
)

// SessionEventRecord 是 Go DB 中保存的标准会话事件。
type SessionEventRecord struct {
	ID          string
	SessionID   string
	EventType   string
	PayloadJSON string
	CreatedAt   string
}

// NormalizeSessionBotID 空字符串为普通会话。
func NormalizeSessionBotID(raw string) string {
	return strings.TrimSpace(raw)
}

// SessionSummaryRecord 是 DB 事件源中的会话列表摘要。
type SessionSummaryRecord struct {
	SessionID   string
	OwnerUserID string
	BotID       string
	CreatedAt   string
	UpdatedAt   string
	EventCount  int
	Title       string
	// TitleSource：user=用户改名，ai/空=模型生成。
	TitleSource string
	FirstPrompt string
	Status      string
	LastError   string
}

// ListSessionSummariesByIDs 按 id 读取会话摘要，含 bot_id 会话。
func (s *Store) ListSessionSummariesByIDs(ctx context.Context, ownerUserID string, sessionIDs []string) (map[string]SessionSummaryRecord, error) {
	out := map[string]SessionSummaryRecord{}
	ownerUserID = strings.TrimSpace(ownerUserID)
	ids := make([]string, 0, len(sessionIDs))
	seen := map[string]struct{}{}
	for _, id := range sessionIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if ownerUserID == "" || len(ids) == 0 {
		return out, nil
	}
	placeholders := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids)+1)
	args = append(args, ownerUserID)
	for _, id := range ids {
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)+1))
		args = append(args, id)
	}
	rows, err := s.query(ctx, `SELECT id, owner_user_id, COALESCE(bot_id, ''), created_at, updated_at, event_count, title, COALESCE(title_source, ''), first_prompt, status, last_error
		FROM sessions WHERE owner_user_id = $1 AND id IN (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item SessionSummaryRecord
		if err := rows.Scan(&item.SessionID, &item.OwnerUserID, &item.BotID, &item.CreatedAt, &item.UpdatedAt, &item.EventCount, &item.Title, &item.TitleSource, &item.FirstPrompt, &item.Status, &item.LastError); err != nil {
			return nil, err
		}
		item.BotID = NormalizeSessionBotID(item.BotID)
		out[item.SessionID] = item
	}
	return out, rows.Err()
}

// ListBotWorkSessions 名下非本尊的活会话，按创建时间新到旧。
// 时间线把长任务按创建顺序插进轮次之间；用更新时间排序会让早先建的任务因后续触碰而聚到一起。
func (s *Store) ListBotWorkSessions(ctx context.Context, ownerUserID, botID, mainSessionID string) ([]SessionSummaryRecord, error) {
	byBot, err := s.ListLiveBotWorkSessions(ctx, ownerUserID)
	if err != nil {
		return nil, err
	}
	botID = strings.TrimSpace(botID)
	mainSessionID = strings.TrimSpace(mainSessionID)
	rows := byBot[botID]
	if mainSessionID == "" {
		return rows, nil
	}
	out := make([]SessionSummaryRecord, 0, len(rows))
	for _, row := range rows {
		if row.SessionID == mainSessionID {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

// ListLiveBotWorkSessions 一次取出该用户所有助手名下的活会话，按 bot_id 分组、创建时间新到旧。
func (s *Store) ListLiveBotWorkSessions(ctx context.Context, ownerUserID string) (map[string][]SessionSummaryRecord, error) {
	out := map[string][]SessionSummaryRecord{}
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" {
		return out, nil
	}
	rows, err := s.query(ctx, `SELECT id, owner_user_id, COALESCE(bot_id, ''), created_at, updated_at, event_count, title, COALESCE(title_source, ''), first_prompt, status, last_error
		FROM sessions WHERE owner_user_id = $1 AND archived_at = '' AND BTRIM(COALESCE(bot_id, '')) <> ''
		ORDER BY created_at DESC, id DESC`, ownerUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item SessionSummaryRecord
		if err := rows.Scan(&item.SessionID, &item.OwnerUserID, &item.BotID, &item.CreatedAt, &item.UpdatedAt, &item.EventCount, &item.Title, &item.TitleSource, &item.FirstPrompt, &item.Status, &item.LastError); err != nil {
			return nil, err
		}
		item.BotID = NormalizeSessionBotID(item.BotID)
		if item.BotID == "" {
			continue
		}
		out[item.BotID] = append(out[item.BotID], item)
	}
	return out, rows.Err()
}

// PersistSessionEvent 写入会话事件；同一 (run,index) 的 item.completed 原地合并。
func (s *Store) PersistSessionEvent(ctx context.Context, envelope wsx.Envelope, payloadJSON string) error {
	if s == nil {
		return errors.New("store is not initialized")
	}
	sessionID := strings.TrimSpace(envelope.SessionID)
	eventID := strings.TrimSpace(envelope.EventID)
	eventType := strings.TrimSpace(envelope.Type)
	if sessionID == "" || eventID == "" || eventType == "" {
		return errors.New("session event requires id, session id and type")
	}
	forgetReplayPlan(sessionID)
	createdAt := envelope.Timestamp.Format(time.RFC3339Nano)
	if index, ok := itemCompletedIndex(envelope); ok {
		runID := strings.TrimSpace(envelope.RunID)
		if runID == "" {
			runID = "main"
		}
		var existingID string
		err := s.queryRow(ctx, `
			SELECT id FROM session_events
			WHERE session_id = $1
			  AND event_type = 'item.completed'
			  AND `+deltaIndexNumericFilter+`
			  AND `+deltaIndexExpr+` = $2
			  AND `+deltaRunExpr+` = $3
			ORDER BY created_at DESC
			LIMIT 1`, sessionID, index, runID).Scan(&existingID)
		if err == nil && strings.TrimSpace(existingID) != "" {
			if err := s.Exec(ctx, `UPDATE session_events SET payload_json = $1 WHERE id = $2`,
				payloadJSON, existingID); err != nil {
				return err
			}
			return s.upsertSessionSummaryFromEnvelope(ctx, envelope, false)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	if err := s.Exec(ctx, `INSERT INTO session_events (id, session_id, event_type, payload_json, created_at) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (id) DO UPDATE SET session_id = excluded.session_id, event_type = excluded.event_type, payload_json = excluded.payload_json, created_at = excluded.created_at`,
		eventID, sessionID, eventType, payloadJSON, createdAt); err != nil {
		return err
	}
	return s.upsertSessionSummaryFromEnvelope(ctx, envelope, true)
}

func itemCompletedIndex(envelope wsx.Envelope) (index int, ok bool) {
	if envelope.Type != "item.completed" {
		return 0, false
	}
	data, dataOK := envelope.Data.(map[string]any)
	if !dataOK {
		return 0, false
	}
	index, indexOK := intFromJSONNumber(data["index"])
	if !indexOK || index < 0 {
		return 0, false
	}
	return index, true
}

func conversationDeltaActionIndex(envelope wsx.Envelope) (action string, index int, ok bool) {
	if envelope.Type != "conversation.delta" {
		return "", 0, false
	}
	data, dataOK := envelope.Data.(map[string]any)
	if !dataOK {
		return "", 0, false
	}
	action = strings.TrimSpace(stringFromAny(data["action"]))
	index, indexOK := intFromJSONNumber(data["index"])
	if action == "" || !indexOK || index < 0 {
		return "", 0, false
	}
	return action, index, true
}

// ListSessionEvents 按写入顺序读取指定 session 的标准事件。
// 同刻事件以 id 作稳定次序，避免仅 ORDER BY created_at 时 message_added 乱序触发 index OOR。
func (s *Store) ListSessionEvents(ctx context.Context, sessionID string) ([]SessionEventRecord, error) {
	rows, err := s.query(ctx, `SELECT id, session_id, event_type, payload_json, created_at FROM session_events WHERE session_id = $1 ORDER BY created_at ASC, id ASC`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSessionEventRecords(rows)
}

// ListSessionEventsForRuntimeContext 冷启动模型上下文：最后一次 context.checkpoint 及其后的事件。
// 无检查点时退回全量；有检查点时避免把压缩前的 toast/工具结果整表拉进内存。
func (s *Store) ListSessionEventsForRuntimeContext(ctx context.Context, sessionID string) ([]SessionEventRecord, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, errors.New("session history requires session id")
	}
	var cpID, cpCreated string
	err := s.queryRow(ctx, `SELECT id, created_at FROM session_events
		WHERE session_id = $1 AND event_type = $2
		ORDER BY created_at DESC, id DESC
		LIMIT 1`, sessionID, ContextCheckpointEvent).Scan(&cpID, &cpCreated)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return s.ListSessionEvents(ctx, sessionID)
	case err != nil:
		return nil, err
	}
	rows, err := s.query(ctx, `SELECT id, session_id, event_type, payload_json, created_at FROM session_events
		WHERE session_id = $1
		  AND (created_at > $2 OR (created_at = $2 AND id >= $3))
		ORDER BY created_at ASC, id ASC`, sessionID, cpCreated, cpID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSessionEventRecords(rows)
}

func scanSessionEventRecords(rows *sql.Rows) ([]SessionEventRecord, error) {
	out := []SessionEventRecord{}
	for rows.Next() {
		var item SessionEventRecord
		if err := rows.Scan(&item.ID, &item.SessionID, &item.EventType, &item.PayloadJSON, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// SessionListQuery 会话列表分页。bot_id 为空的是普通会话。
type SessionListQuery struct {
	Limit  int
	Offset int
}

// QuerySessionSummaries 从 DB 会话事件和显式创建记录中汇总历史会话。
// session_events 是已发生对话的真相源，session_overrides 覆盖已创建但尚未发消息的空会话。
// 归属按 owner_user_id 单租户过滤；bot_id 有值的助手会话不出现。
func (s *Store) QuerySessionSummaries(ctx context.Context, ownerUserID string, q SessionListQuery) ([]SessionSummaryRecord, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" {
		return nil, errors.New("session summaries require owner user id")
	}
	limit, offset := q.Limit, q.Offset
	merged := map[string]SessionSummaryRecord{}
	// 归档会话（archived_at <> ''）不出现在列表里：左栏「归档」= 隐藏，不删数据。
	// bot_id 为空是普通会话，有值是助手名下会话（本尊或长任务），不出现在会话列表。
	sessionRows, err := s.query(ctx, `SELECT id, owner_user_id, COALESCE(bot_id, ''), created_at, updated_at, event_count, title, COALESCE(title_source, ''), first_prompt, status, last_error FROM sessions WHERE owner_user_id = $1 AND archived_at = '' AND BTRIM(COALESCE(bot_id, '')) = ''`, ownerUserID)
	if err != nil {
		return nil, err
	}
	for sessionRows.Next() {
		var item SessionSummaryRecord
		if err := sessionRows.Scan(&item.SessionID, &item.OwnerUserID, &item.BotID, &item.CreatedAt, &item.UpdatedAt, &item.EventCount, &item.Title, &item.TitleSource, &item.FirstPrompt, &item.Status, &item.LastError); err != nil {
			_ = sessionRows.Close()
			return nil, err
		}
		item.BotID = NormalizeSessionBotID(item.BotID)
		merged[item.SessionID] = item
	}
	if err := sessionRows.Close(); err != nil {
		return nil, err
	}
	// overrides 里的会话可能没有 sessions 行（只写过覆盖配置）；已归档的会话同样不出现。
	overrideRows, err := s.query(ctx, `SELECT o.session_id, o.owner_user_id, o.created_at, o.updated_at FROM session_overrides o
		LEFT JOIN sessions s ON s.id = o.session_id
		WHERE o.owner_user_id = $1 AND COALESCE(s.archived_at, '') = ''
			AND BTRIM(COALESCE(s.bot_id, '')) = ''`, ownerUserID)
	if err != nil {
		return nil, err
	}
	for overrideRows.Next() {
		var item SessionSummaryRecord
		if err := overrideRows.Scan(&item.SessionID, &item.OwnerUserID, &item.CreatedAt, &item.UpdatedAt); err != nil {
			_ = overrideRows.Close()
			return nil, err
		}
		existing := merged[item.SessionID]
		if existing.SessionID == "" {
			// 只有 overrides、尚无 sessions 行：用覆盖记录的时间占位。
			item.Status = "idle"
			item.BotID = ""
			merged[item.SessionID] = item
			continue
		}
		// 已有 sessions 行时，列表「最近活动」只认 sessions / 事件时间。
		// 切工作环境会批量改 session_overrides.updated_at，不能拿来顶列表顺序。
		if existing.CreatedAt == "" || (item.CreatedAt != "" && item.CreatedAt < existing.CreatedAt) {
			existing.CreatedAt = item.CreatedAt
		}
		merged[item.SessionID] = existing
	}
	if err := overrideRows.Close(); err != nil {
		return nil, err
	}
	// session_events 按 session_id 反查归属：只取属于该用户的 sessions。
	// 走 sessions.owner_user_id 索引，避免百万级 session_events 全表 JSONB 扫描。
	eventRows, err := s.query(ctx, `SELECT se.session_id, MIN(se.created_at), MAX(se.created_at), COUNT(*) FROM session_events se
		JOIN sessions s ON s.id = se.session_id
		WHERE s.owner_user_id = $1 AND s.archived_at = '' AND BTRIM(COALESCE(s.bot_id, '')) = '' GROUP BY se.session_id`, ownerUserID)
	if err != nil {
		return nil, err
	}
	for eventRows.Next() {
		var sessionID, createdAt, updatedAt string
		var eventCount int
		if err := eventRows.Scan(&sessionID, &createdAt, &updatedAt, &eventCount); err != nil {
			_ = eventRows.Close()
			return nil, err
		}
		item := merged[sessionID]
		item.SessionID = sessionID
		item.OwnerUserID = ownerUserID
		item.EventCount = eventCount
		if item.Status == "" {
			item.Status = "idle"
		}
		if item.CreatedAt == "" || (createdAt != "" && createdAt < item.CreatedAt) {
			item.CreatedAt = createdAt
		}
		if item.UpdatedAt == "" || updatedAt > item.UpdatedAt {
			item.UpdatedAt = updatedAt
		}
		merged[sessionID] = item
	}
	if err := eventRows.Close(); err != nil {
		return nil, err
	}
	out := make([]SessionSummaryRecord, 0, len(merged))
	for _, item := range merged {
		if strings.TrimSpace(item.SessionID) == "" {
			continue
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].SessionID > out[j].SessionID
	})
	if offset > len(out) {
		return []SessionSummaryRecord{}, nil
	}
	out = out[offset:]
	if limit > 0 && limit < len(out) {
		out = out[:limit]
	}
	return out, nil
}

// ArchiveSession 归档会话：只写 archived_at，数据（事件/标题/覆盖）全部保留，列表不再返回。
// 语义对齐左栏「归档」按钮：不可见但可恢复，区别于 DeleteSessionData 的物理删除。
func (s *Store) ArchiveSession(ctx context.Context, ownerUserID string, sessionID string) (bool, error) {
	return s.setSessionArchived(ctx, ownerUserID, sessionID, true)
}

// RestoreSession 取消归档，让会话重新出现在列表里。
func (s *Store) RestoreSession(ctx context.Context, ownerUserID string, sessionID string) (bool, error) {
	return s.setSessionArchived(ctx, ownerUserID, sessionID, false)
}

func (s *Store) setSessionArchived(ctx context.Context, ownerUserID string, sessionID string, archived bool) (bool, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	sessionID = strings.TrimSpace(sessionID)
	if ownerUserID == "" {
		return false, errors.New("archive session requires owner user id")
	}
	if sessionID == "" {
		return false, errors.New("archive session requires session id")
	}
	// 归属按 owner_user_id 校验，避免串改他人会话。
	owned, err := s.SessionOwnedByUser(ctx, sessionID, ownerUserID)
	if err != nil {
		return false, err
	}
	if !owned {
		return false, nil
	}
	archivedAt := ""
	if archived {
		archivedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	// upsert：只有 session_overrides 没有 sessions 行的会话（老数据）也要能归档，
	// 已存在的行只改 archived_at，不动标题/计数/时间线。
	if _, err := s.exec(ctx, `INSERT INTO sessions (id, owner_user_id, status, title, first_prompt, event_count, last_error, archived_at, created_at, updated_at)
		VALUES ($1, $2, 'idle', '', '', 0, '', $3, $4, $4)
		ON CONFLICT (id) DO UPDATE SET archived_at = excluded.archived_at`,
		sessionID, ownerUserID, archivedAt, now); err != nil {
		return false, err
	}
	if archived {
		if _, err := s.exec(ctx, `UPDATE bots SET session_id = '', next_wake_at = '', wake_text = '', wake_cron = '', updated_at = $1
			WHERE session_id = $2 AND owner_user_id = $3`,
			now, sessionID, ownerUserID); err != nil {
			return false, err
		}
	}
	return true, nil
}

// DeleteSessionData 删除一个会话在 DB 真相源中的所有运行态数据。
func (s *Store) DeleteSessionData(ctx context.Context, ownerUserID string, sessionID string) (bool, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	sessionID = strings.TrimSpace(sessionID)
	if ownerUserID == "" {
		return false, errors.New("delete session requires owner user id")
	}
	if sessionID == "" {
		return false, errors.New("delete session requires session id")
	}
	// 归属按 owner_user_id 校验，避免串删他人会话。
	owned, err := s.SessionOwnedByUser(ctx, sessionID, ownerUserID)
	if err != nil {
		return false, err
	}
	if !owned {
		return false, nil
	}
	if err := s.PurgeSessionAssociations(ctx, ownerUserID, sessionID); err != nil {
		return false, err
	}
	return true, nil
}

// DecodeSessionEnvelopes 将 DB payload 还原为标准 v3 envelope。
func DecodeSessionEnvelopes(records []SessionEventRecord) ([]wsx.Envelope, error) {
	envelopes := make([]wsx.Envelope, 0, len(records))
	for _, record := range records {
		var envelope wsx.Envelope
		if err := json.Unmarshal([]byte(record.PayloadJSON), &envelope); err != nil {
			return nil, err
		}
		envelopes = append(envelopes, envelope)
	}
	return envelopes, nil
}

// compactedReplaySlot 是折叠后的单条最终消息，附带 UI 回放所需的 delta 元数据。
type compactedReplaySlot struct {
	Message          map[string]any
	ScheduledTrigger bool
	Beat             string
	MessageStage     string
	AgentName        string
	TurnID           string
	RunID            string
	// Index 是该消息在所属 run 内的下标（前端按 run buffer 应用）。
	Index        int
	Timestamp    time.Time
	ContextUsage any
	SessionUsage any
}

// RebuildSessionMessages 从 conversation.delta 重建主 run 最终消息数组（供执行器 / usage 回退）。
// 子 agent run 有独立 index 空间，不得并入 main。
func RebuildSessionMessages(records []SessionEventRecord) ([]map[string]any, error) {
	byRun, err := rebuildCompactedReplaySlotsByRun(records)
	if err != nil {
		return nil, err
	}
	mainSlots := nonEmptyReplaySlots(byRun["main"])
	messages := make([]map[string]any, 0, len(mainSlots))
	for _, slot := range mainSlots {
		messages = append(messages, slot.Message)
	}
	return messages, nil
}

// ContextCheckpointEvent 是 agentloop 改写模型上下文（/clear、压缩）时落库的事件：
// data.fromIndex 之前的 main 槽位由 data.messages 代替进入模型上下文；展示历史不受影响。
const ContextCheckpointEvent = "context.checkpoint"

// RuntimeContext 是冷启动会话的模型上下文。
type RuntimeContext struct {
	Messages []map[string]any
	// NextIndex main run 下一条记录的下标（含缺口的真实槽位数）。
	NextIndex int
}

// RebuildRuntimeContext 冷启动上下文 = 最后一个检查点的 messages + 其 fromIndex 起的 main 非空槽位。
// NextIndex 取「折叠槽位数」与「最后检查点 fromIndex」的较大值，保证协议切换 / 仅有检查点时也不会从 0 重写旧槽。
func RebuildRuntimeContext(records []SessionEventRecord) (RuntimeContext, error) {
	byRun, err := rebuildCompactedReplaySlotsByRun(records)
	if err != nil {
		return RuntimeContext{}, err
	}
	main := byRun["main"]
	out := RuntimeContext{NextIndex: len(main)}
	from := 0
	checkpointFrom := 0
	for _, record := range records {
		if record.EventType != ContextCheckpointEvent {
			continue
		}
		var envelope wsx.Envelope
		if err := json.Unmarshal([]byte(record.PayloadJSON), &envelope); err != nil {
			return RuntimeContext{}, err
		}
		data, _ := envelope.Data.(map[string]any)
		index, ok := intFromJSONNumber(data["fromIndex"])
		if !ok || index < 0 {
			return RuntimeContext{}, errors.New("context.checkpoint fromIndex must be non-negative number")
		}
		raw, _ := data["messages"].([]any)
		base := make([]map[string]any, 0, len(raw))
		for _, item := range raw {
			if msg, ok := item.(map[string]any); ok && msg != nil {
				base = append(base, msg)
			}
		}
		from = index
		if index > checkpointFrom {
			checkpointFrom = index
		}
		out.Messages = base
	}
	if from > len(main) {
		from = len(main)
	}
	for _, slot := range nonEmptyReplaySlots(main[from:]) {
		out.Messages = append(out.Messages, slot.Message)
	}
	if out.Messages == nil {
		out.Messages = []map[string]any{}
	}
	if out.NextIndex < checkpointFrom {
		out.NextIndex = checkpointFrom
	}
	return out, nil
}

// RebuildMainSlots 折叠 main run 的 conversation.delta；下标即 delta 的 index，缺口空槽为 nil。
func RebuildMainSlots(records []SessionEventRecord) ([]map[string]any, error) {
	byRun, err := rebuildCompactedReplaySlotsByRun(records)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, len(byRun["main"]))
	for i, slot := range byRun["main"] {
		out[i] = slot.Message
	}
	return out, nil
}

// DeleteContextCheckpointsAfter 删除 fromIndex 大于 index 的上下文检查点：
// 这些检查点的摘要覆盖了 index 之后的 main 消息，截断时间线后不再进入模型上下文。
func (s *Store) DeleteContextCheckpointsAfter(ctx context.Context, sessionID string, index int) error {
	return s.Exec(ctx, `DELETE FROM session_events
		WHERE session_id = $1
		  AND event_type = $2
		  AND (payload_json::jsonb -> 'data' ->> 'fromIndex')::int > $3`,
		strings.TrimSpace(sessionID), ContextCheckpointEvent, index)
}

// nonEmptyReplaySlots 去掉 index 缺口填充的空槽，保留真实消息及其 per-run Index。
func nonEmptyReplaySlots(slots []compactedReplaySlot) []compactedReplaySlot {
	if len(slots) == 0 {
		return slots
	}
	out := make([]compactedReplaySlot, 0, len(slots))
	for _, slot := range slots {
		if slot.Message == nil {
			continue
		}
		out = append(out, slot)
	}
	return out
}

// padReplaySlotsThrough 将 run 槽位补齐到 index（含），供乱序/缺口 delta 对齐下标。
func padReplaySlotsThrough(slots []compactedReplaySlot, index int, runID string, ts time.Time) []compactedReplaySlot {
	for len(slots) <= index {
		slots = append(slots, compactedReplaySlot{
			RunID:     runID,
			Index:     len(slots),
			Timestamp: ts,
		})
	}
	return slots
}

// deltaRunID 是 envelope 所在的 run；空串归到 main。
func deltaRunID(envelope wsx.Envelope) string {
	if runID := strings.TrimSpace(envelope.RunID); runID != "" {
		return runID
	}
	return "main"
}

// deltaSlotFromEnvelope 把一条 conversation.delta 解成回放槽位与动作。
// 非 delta 事件返回 ok=false；message_removed 只带回下标，供调用方按下标删除。
func deltaSlotFromEnvelope(envelope wsx.Envelope) (action string, slot compactedReplaySlot, ok bool, err error) {
	data, isObject := envelope.Data.(map[string]any)
	if !isObject {
		data = map[string]any{}
	}
	switch envelope.Type {
	case "item.started":
		action = "message_added"
	case "item.completed":
		// completed 覆盖同 index（等同旧 message_updated 终态）。
		action = "message_updated"
	case "item.removed":
		action = "message_removed"
	case "conversation.delta":
		action = strings.TrimSpace(stringFromAny(data["action"]))
		if action == "" {
			return "", compactedReplaySlot{}, false, errors.New("conversation.delta action is required")
		}
	default:
		return "", compactedReplaySlot{}, false, nil
	}
	index, hasIndex := intFromJSONNumber(data["index"])
	if !hasIndex {
		return "", compactedReplaySlot{}, false, errors.New("timeline index must be number")
	}
	if index < 0 {
		return "", compactedReplaySlot{}, false, errors.New("timeline index must be non-negative")
	}
	slot = compactedReplaySlot{Index: index, RunID: deltaRunID(envelope)}
	if action == "message_removed" {
		return action, slot, true, nil
	}
	message, isObject := data["message"].(map[string]any)
	if !isObject || message == nil {
		// item.started 可无 message；跳过不占槽。
		if envelope.Type == "item.started" {
			return "", compactedReplaySlot{}, false, nil
		}
		return "", compactedReplaySlot{}, false, errors.New("timeline message must be object")
	}
	slot.Message = message
	slot.ScheduledTrigger = boolFromAny(data["scheduledTrigger"])
	slot.Beat = strings.TrimSpace(stringFromAny(data["beat"]))
	slot.MessageStage = strings.TrimSpace(stringFromAny(data["messageStage"]))
	if slot.MessageStage == "" {
		slot.MessageStage = itemKindToStage(stringFromAny(data["itemKind"]))
	}
	slot.AgentName = strings.TrimSpace(envelope.AgentName)
	slot.TurnID = strings.TrimSpace(envelope.TurnID)
	slot.Timestamp = envelope.Timestamp
	slot.ContextUsage = data["contextUsage"]
	slot.SessionUsage = data["sessionUsage"]
	return action, slot, true, nil
}

func itemKindToStage(kind string) string {
	switch strings.TrimSpace(kind) {
	case "tool_use":
		return "tool_call"
	case "tool_result":
		return "tool_result"
	default:
		return "normal"
	}
}

// decodeDeltaPayloads 只解码给定 payload；返回其中的回放槽位（跳过 remove）。
func decodeDeltaSlots(payloads []string) ([]compactedReplaySlot, error) {
	slots := make([]compactedReplaySlot, 0, len(payloads))
	for _, raw := range payloads {
		var envelope wsx.Envelope
		if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
			return nil, err
		}
		action, slot, ok, err := deltaSlotFromEnvelope(envelope)
		if err != nil {
			return nil, err
		}
		if !ok || action == "message_removed" {
			continue
		}
		slots = append(slots, slot)
	}
	return slots, nil
}

// decodeSessionPayloads 解码一组历史事件 payload。
func decodeSessionPayloads(payloads []string) ([]wsx.Envelope, error) {
	envelopes := make([]wsx.Envelope, 0, len(payloads))
	for _, raw := range payloads {
		var envelope wsx.Envelope
		if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
			return nil, err
		}
		envelopes = append(envelopes, envelope)
	}
	return envelopes, nil
}

// rebuildCompactedReplaySlotsByRun 将原始 delta 按 runId 分桶折叠；各 run 独立 index 空间。
func rebuildCompactedReplaySlotsByRun(records []SessionEventRecord) (map[string][]compactedReplaySlot, error) {
	envelopes, err := DecodeSessionEnvelopes(records)
	if err != nil {
		return nil, err
	}
	byRun := map[string][]compactedReplaySlot{}
	for _, envelope := range envelopes {
		action, slot, ok, err := deltaSlotFromEnvelope(envelope)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		runID, index := slot.RunID, slot.Index
		slots := byRun[runID]
		if action == "message_removed" {
			// 与前端一致：越界 remove 忽略，避免历史脏数据堵死整页回放。
			if index >= len(slots) {
				continue
			}
			slots = append(slots[:index], slots[index+1:]...)
			for i := index; i < len(slots); i++ {
				slots[i].Index = i
			}
			byRun[runID] = slots
			continue
		}
		switch action {
		case "message_added":
			// 缺口/乱序时先 pad 再写入，对齐前端 ChatTranscriptStore.padThrough，避免整页回放失败。
			if index > len(slots) {
				slots = padReplaySlotsThrough(slots, index-1, runID, envelope.Timestamp)
			}
			if index == len(slots) {
				slots = append(slots, slot)
			} else {
				slots = append(slots[:index], append([]compactedReplaySlot{slot}, slots[index:]...)...)
				for i := index; i < len(slots); i++ {
					slots[i].Index = i
				}
			}
		case "message_updated":
			if index >= len(slots) {
				slots = padReplaySlotsThrough(slots, index, runID, envelope.Timestamp)
			}
			slots[index] = slot
		default:
			return nil, errors.New("conversation.delta action is unsupported")
		}
		byRun[runID] = slots
	}
	return byRun, nil
}

// CompactSlotsToHistoryMessages 将折叠槽位转为有序历史快照（非 delta 语义）。
// 数组顺序即渲染顺序；index 仅用于与实时流对齐 run buffer 槽位。
func CompactSlotsToHistoryMessages(slots []compactedReplaySlot) []map[string]any {
	out := make([]map[string]any, 0, len(slots))
	for _, slot := range slots {
		if slot.Message == nil {
			continue
		}
		runID := strings.TrimSpace(slot.RunID)
		if runID == "" {
			runID = "main"
		}
		index := slot.Index
		if index < 0 {
			index = 0
		}
		ts := slot.Timestamp
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		item := map[string]any{
			"runId":   runID,
			"index":   index,
			"message": slot.Message,
			"ts":      ts.UTC().Format(time.RFC3339Nano),
		}
		if stage := strings.TrimSpace(slot.MessageStage); stage != "" {
			item["messageStage"] = stage
		}
		if slot.ScheduledTrigger {
			item["scheduledTrigger"] = true
		}
		if beat := strings.TrimSpace(slot.Beat); beat != "" {
			item["beat"] = beat
		}
		if agent := strings.TrimSpace(slot.AgentName); agent != "" {
			item["agentName"] = agent
		}
		if turnID := strings.TrimSpace(slot.TurnID); turnID != "" {
			item["turnId"] = turnID
		}
		if slot.ContextUsage != nil {
			item["contextUsage"] = slot.ContextUsage
		}
		out = append(out, item)
	}
	return out
}

// 回放列表：用户/助手正文短预览；工具保留标题用短入参，结果/截图展开再拉 full。
const historyWireMaxTextRunes = 800
const historyWireToolInputRunes = 160

// 工具行标题优先字段（与前端 toolInputSummary / formatToolInputTitle 对齐；reason 最先）。
var historyWireToolTitleKeys = []string{
	"reason",
	"action", "title", "nodeId", "command", "pattern", "file_path", "path",
	"prompt", "description", "query", "url", "skill",
}

// SlimHistoryMessagesForWire 回放列表摘要：工具保留标题短入参，去掉结果/截图/thinking。
func SlimHistoryMessagesForWire(items []map[string]any) {
	for _, item := range items {
		if item == nil {
			continue
		}
		delete(item, "contextUsage")
		item["summary"] = true
		slimHistoryMessageNode(item["message"])
	}
}

func slimHistoryMessageNode(raw any) {
	msg, ok := raw.(map[string]any)
	if !ok || msg == nil {
		return
	}
	if inner, ok := msg["message"].(map[string]any); ok && inner != nil {
		slimHistoryContentValue(inner["content"])
	}
	slimHistoryContentValue(msg["content"])
}

func slimHistoryContentValue(raw any) {
	switch content := raw.(type) {
	case []any:
		for _, part := range content {
			slimHistoryContentBlock(part)
		}
	case []map[string]any:
		for _, part := range content {
			slimHistoryContentBlock(part)
		}
	}
}

func slimHistoryContentBlock(raw any) {
	block, ok := raw.(map[string]any)
	if !ok || block == nil {
		return
	}
	typ := strings.TrimSpace(stringValue(block["type"]))
	switch typ {
	case "tool_use":
		id := block["id"]
		name := block["name"]
		startedAt := block["startedAt"]
		// 列表标题：已有 title 优先（落库时写好的），否则从入参算（reason || 入参一行）。
		title := ""
		if existing, ok := block["title"].(string); ok {
			title = strings.TrimSpace(existing)
		}
		if title == "" {
			title = tooltitle.FromInput(block["input"])
		}
		input := slimToolUseInputForWire(block["input"])
		for k := range block {
			delete(block, k)
		}
		block["type"] = "tool_use"
		if id != nil {
			block["id"] = id
		}
		if name != nil {
			block["name"] = name
		}
		if title != "" {
			block["title"] = title
		}
		if startedAt != nil && strings.TrimSpace(stringValue(startedAt)) != "" {
			block["startedAt"] = startedAt
		}
		if input != nil {
			block["input"] = input
		}
	case "tool_result":
		toolUseID := block["tool_use_id"]
		isErr := block["is_error"]
		durationMs := block["durationMs"]
		for k := range block {
			delete(block, k)
		}
		block["type"] = "tool_result"
		if toolUseID != nil {
			block["tool_use_id"] = toolUseID
		}
		if isErr != nil {
			block["is_error"] = isErr
		}
		if durationMs != nil {
			block["durationMs"] = durationMs
		}
	case "thinking":
		block["thinking"] = ""
	case "text":
		if text, ok := block["text"].(string); ok {
			block["text"] = trimHistoryText(text, historyWireMaxTextRunes)
		}
	default:
		delete(block, "images")
		if source, ok := block["source"].(map[string]any); ok && source != nil {
			delete(source, "data")
			source["omitted"] = true
		}
		if text, ok := block["text"].(string); ok {
			block["text"] = trimHistoryText(text, historyWireMaxTextRunes)
		}
		if content, ok := block["content"].(string); ok {
			block["content"] = trimHistoryText(content, historyWireMaxTextRunes)
		}
	}
}

// flattenHistoryMCPEnvelope Cursor ACP 信封 → 扁平入参（与 tools.FlattenMCPEnvelope 同口径）。
func flattenHistoryMCPEnvelope(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	nested, ok := input["args"].(map[string]any)
	if !ok || len(nested) == 0 {
		return input
	}
	for k := range input {
		switch k {
		case "args", "providerIdentifier", "toolName":
			continue
		default:
			return input
		}
	}
	return nested
}

// slimToolUseInputForWire 只留标题字段并截断字符串，去掉 Write/Edit 大正文等。
func slimToolUseInputForWire(raw any) map[string]any {
	input, ok := raw.(map[string]any)
	if !ok || input == nil {
		return nil
	}
	input = flattenHistoryMCPEnvelope(input)
	// 有 reason 时折叠标题只用它，与前端一致。
	if reason, ok := input["reason"].(string); ok {
		if trimmed := strings.TrimSpace(reason); trimmed != "" {
			return map[string]any{"reason": trimHistoryText(trimmed, historyWireToolInputRunes)}
		}
	}
	out := make(map[string]any, 4)
	for _, key := range historyWireToolTitleKeys {
		if key == "reason" {
			continue
		}
		v, exists := input[key]
		if !exists {
			continue
		}
		if s, ok := v.(string); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				out[key] = trimHistoryText(trimmed, historyWireToolInputRunes)
			}
			continue
		}
		out[key] = v
	}
	for _, key := range []string{"args", "files"} {
		arr, ok := input[key].([]any)
		if !ok || len(arr) == 0 {
			continue
		}
		parts := make([]any, 0, len(arr))
		for i, item := range arr {
			if i >= 8 {
				break
			}
			s, ok := item.(string)
			if !ok {
				continue
			}
			parts = append(parts, trimHistoryText(s, 80))
		}
		if len(parts) > 0 {
			out[key] = parts
		}
	}
	if len(out) > 0 {
		return out
	}
	// 无优先字段时，挑几个短字符串键兜底，避免标题只剩工具名。
	for key, v := range input {
		if len(out) >= 4 {
			break
		}
		s, ok := v.(string)
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		out[key] = trimHistoryText(trimmed, historyWireToolInputRunes)
	}
	if len(out) == 0 {
		return map[string]any{}
	}
	return out
}

func trimHistoryText(text string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes]) + "…"
}

// LastHistoryContextUsage 取本页快照中最后一条带 contextUsage 的值（main 优先）。
// 注意：compact 槽位来自 conversation.delta，通常只有廉价总量、不含 categories。
func LastHistoryContextUsage(slots []compactedReplaySlot) any {
	var fallback any
	for i := len(slots) - 1; i >= 0; i-- {
		slot := slots[i]
		if slot.ContextUsage == nil || slot.Message == nil {
			continue
		}
		runID := strings.TrimSpace(slot.RunID)
		if runID == "" || runID == "main" {
			return slot.ContextUsage
		}
		if fallback == nil {
			fallback = slot.ContextUsage
		}
	}
	return fallback
}

// ContextUsageHasCategories 判断 contextUsage 是否携带可用分类明细。
func ContextUsageHasCategories(usage any) bool {
	return contextUsageHasCategories(usage)
}

// contextUsageHasCategories 判断 contextUsage 是否携带可用分类明细。
func contextUsageHasCategories(usage any) bool {
	row, ok := usage.(map[string]any)
	if !ok || row == nil {
		return false
	}
	for _, item := range contextUsageCategoryItems(row["categories"]) {
		cat, ok := item.(map[string]any)
		if !ok || cat == nil {
			continue
		}
		name := strings.TrimSpace(stringFromAny(cat["name"]))
		tokens, tokensOK := intFromJSONNumber(cat["tokens"])
		color := strings.TrimSpace(stringFromAny(cat["color"]))
		if name != "" && tokensOK && tokens > 0 && color != "" {
			return true
		}
	}
	return false
}

// contextUsageCategoryItems 兼容 JSON 回放的 []any 与内存态 []map[string]any。
func contextUsageCategoryItems(raw any) []any {
	switch typed := raw.(type) {
	case []any:
		return typed
	case []map[string]any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			if item == nil {
				continue
			}
			out = append(out, item)
		}
		return out
	default:
		return nil
	}
}

// LastDetailedSessionMetaContextUsage 取事件流中最后一条带分类明细的 session.meta contextUsage。
// 明细由 scheduleDetailedContextUsageEmit 异步写入；compact 槽位不会收录 session.meta。
func LastDetailedSessionMetaContextUsage(records []SessionEventRecord) any {
	envelopes, err := DecodeSessionEnvelopes(records)
	if err != nil {
		return nil
	}
	return lastDetailedContextUsage(envelopes)
}

// lastDetailedContextUsage 按时间先后扫一遍，保留最后一条带分类明细的 session.meta contextUsage。
func lastDetailedContextUsage(envelopes []wsx.Envelope) any {
	var last any
	for _, envelope := range envelopes {
		if envelope.Type != "session.meta" {
			continue
		}
		data, ok := envelope.Data.(map[string]any)
		if !ok || data == nil {
			continue
		}
		usage := data["contextUsage"]
		if contextUsageHasCategories(usage) {
			last = usage
		}
	}
	return last
}

// ResolveHistoryContextUsage 回放 Context 占用：优先带 categories 的 session.meta，否则退回 delta 廉价快照。
func ResolveHistoryContextUsage(records []SessionEventRecord, slots []compactedReplaySlot) any {
	if detailed := LastDetailedSessionMetaContextUsage(records); detailed != nil {
		return detailed
	}
	return LastHistoryContextUsage(slots)
}

func boolFromAny(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	default:
		return false
	}
}

func stringFromAny(value any) string {
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	return ""
}

func intFromJSONNumber(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		return int(typed), true
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case json.Number:
		n, err := typed.Int64()
		if err != nil {
			return 0, false
		}
		return int(n), true
	default:
		return 0, false
	}
}
