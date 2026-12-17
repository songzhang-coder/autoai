package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"autoai/agent/internal/common/textutil"
	"autoai/agent/internal/common/wsx"
)

const defaultSessionReplayMessageLimit = 100

// SessionHistory 统一承载会话历史读取、分页与消息折叠逻辑。
type SessionHistory struct {
	store *Store
}

// SessionEventsPage 是 UI 历史回放使用的一页标准事件。
type SessionEventsPage struct {
	Records []SessionEventRecord
	// Envelopes：非 compact（原始事件）回放。
	Envelopes []wsx.Envelope
	// Messages：compact 有序终态快照（按时间线顺序）；展开详情 / 兼容仍用。
	Messages []map[string]any
	// Units：列表已聚合好的渲染单元（tool / message）；执行页签主用。
	Units []map[string]any
	// ContextUsage：compact 本页最后一条可用的上下文占用（供前端一次套用）。
	ContextUsage  any
	HasMore       bool
	NextBefore    string
	NextAfter     string
	MessageCount  int
	RawEventCount int
	Compact       bool
}

// SessionEventsPageOptions 描述历史事件分页读取方向。
type SessionEventsPageOptions struct {
	Limit  int
	Before string
	After  string
}

// CompactedReplayPageOptions 描述折叠后按首次出现时间分页。
// Before/After 为时间游标（created_at|event_id），与 data.index 无关。
// From 为含首条的时间游标，可与 Before 同用（岗位轮详情）。
type CompactedReplayPageOptions struct {
	Limit  int
	Before string
	After  string
	From   string
	// Full 为真时下发库内原文（展开工具 / 岗位轮详情）；默认摘要：工具保留标题短入参。
	Full bool
}

// NewSessionHistory 创建统一历史读取服务。
func NewSessionHistory(store *Store) *SessionHistory {
	return &SessionHistory{store: store}
}

// LoadEvents 读取指定会话的完整历史事件；会话恢复和历史查看必须拿到完整上下文。
func (h *SessionHistory) LoadEvents(ctx context.Context, ownerUserID, sessionID string) (SessionEventsPage, error) {
	if h == nil || h.store == nil {
		return SessionEventsPage{}, errors.New("session history store is not initialized")
	}
	ownerUserID = strings.TrimSpace(ownerUserID)
	sessionID = strings.TrimSpace(sessionID)
	if ownerUserID == "" {
		return SessionEventsPage{}, errors.New("session history requires owner user id")
	}
	if sessionID == "" {
		return SessionEventsPage{}, errors.New("session history requires session id")
	}
	ok, err := h.store.SessionOwnedByUser(ctx, sessionID, ownerUserID)
	if err != nil {
		return SessionEventsPage{}, err
	}
	if !ok {
		return SessionEventsPage{}, sql.ErrNoRows
	}
	records, err := h.store.ListSessionEvents(ctx, sessionID)
	if err != nil {
		return SessionEventsPage{}, err
	}
	envelopes, err := DecodeSessionEnvelopes(records)
	if err != nil {
		return SessionEventsPage{}, err
	}
	page := SessionEventsPage{
		Records:   records,
		Envelopes: envelopes,
	}
	if len(records) > 0 {
		page.NextBefore = records[0].CreatedAt
		page.NextAfter = records[len(records)-1].CreatedAt
	}
	return page, nil
}

// ModelContextView 供 UI「查看 Context」：最近一页 Messages 摘要 + 占用率。
// 长会话不扫全量事件；冷启动完整上下文走 LoadRuntimeContext。
type ModelContextView struct {
	Messages     []map[string]any
	NextIndex    int
	MessageCount int
	ContextUsage any
}

// Context 页签展示近期消息正文预览，条数略多于圆环旁旧摘要。
const contextUsageMessageSummaryLimit = 40

// LoadRuntimeContext 读取冷启动模型上下文：最后一次检查点及其后事件，再折叠。
func (h *SessionHistory) LoadRuntimeContext(ctx context.Context, ownerUserID, sessionID string) (RuntimeContext, error) {
	if h == nil || h.store == nil {
		return RuntimeContext{}, errors.New("session history store is not initialized")
	}
	ownerUserID = strings.TrimSpace(ownerUserID)
	sessionID = strings.TrimSpace(sessionID)
	if ownerUserID == "" {
		return RuntimeContext{}, errors.New("session history requires owner user id")
	}
	if sessionID == "" {
		return RuntimeContext{}, errors.New("session history requires session id")
	}
	ok, err := h.store.SessionOwnedByUser(ctx, sessionID, ownerUserID)
	if err != nil {
		return RuntimeContext{}, err
	}
	if !ok {
		return RuntimeContext{}, sql.ErrNoRows
	}
	records, err := h.store.ListSessionEventsForRuntimeContext(ctx, sessionID)
	if err != nil {
		return RuntimeContext{}, err
	}
	rc, err := RebuildRuntimeContext(records)
	if err != nil {
		return RuntimeContext{}, err
	}
	return RuntimeContext{Messages: rc.Messages, NextIndex: rc.NextIndex}, nil
}

// LoadModelContextView 读占用率与最近几条 Messages 摘要，给 Context Usage 面板。
func (h *SessionHistory) LoadModelContextView(ctx context.Context, ownerUserID, sessionID string) (ModelContextView, error) {
	page, err := h.LoadCompactedReplayPage(ctx, ownerUserID, sessionID, CompactedReplayPageOptions{
		Limit: contextUsageMessageSummaryLimit,
	})
	if err != nil {
		return ModelContextView{}, err
	}
	return ModelContextView{
		Messages:     page.Messages,
		NextIndex:    page.MessageCount,
		MessageCount: page.MessageCount,
		ContextUsage: page.ContextUsage,
	}, nil
}

// LoadRecentContextUsage 只读最近回合边界里的 contextUsage，不扫 compact 回放页。
// 取时间上最新一条占用（总量最新）；分项由 /api/sessions/context 按需重算，避免旧明细钉死总量。
func (h *SessionHistory) LoadRecentContextUsage(ctx context.Context, ownerUserID, sessionID string) (any, error) {
	envelopes, err := h.RecentTurnBoundaryEnvelopes(ctx, ownerUserID, sessionID, compactedReplayUsageWindow)
	if err != nil {
		return nil, err
	}
	for i := len(envelopes) - 1; i >= 0; i-- {
		data, ok := envelopes[i].Data.(map[string]any)
		if !ok || data == nil {
			continue
		}
		if usage := data["contextUsage"]; usage != nil {
			return usage, nil
		}
	}
	return nil, nil
}

// compactedReplayUsageWindow 回放页的 Context 明细只在最近这些回合边界里找。
const compactedReplayUsageWindow = 20

// LoadCompactedReplayPage 按 main 时间线分页回放。
//
// before/after 为首次出现时间游标；MessageCount 为槽位总数。envelope.data.index 仍写在快照里供直播对槽。
func (h *SessionHistory) LoadCompactedReplayPage(ctx context.Context, ownerUserID, sessionID string, opts CompactedReplayPageOptions) (SessionEventsPage, error) {
	if h == nil || h.store == nil {
		return SessionEventsPage{}, errors.New("session history store is not initialized")
	}
	ownerUserID = strings.TrimSpace(ownerUserID)
	sessionID = strings.TrimSpace(sessionID)
	if ownerUserID == "" {
		return SessionEventsPage{}, errors.New("session history requires owner user id")
	}
	if sessionID == "" {
		return SessionEventsPage{}, errors.New("session history requires session id")
	}
	ok, err := h.store.SessionOwnedByUser(ctx, sessionID, ownerUserID)
	if err != nil {
		return SessionEventsPage{}, err
	}
	if !ok {
		return SessionEventsPage{}, sql.ErrNoRows
	}
	before := strings.TrimSpace(opts.Before)
	after := strings.TrimSpace(opts.After)
	from := strings.TrimSpace(opts.From)
	if before != "" && after != "" {
		return SessionEventsPage{}, errors.New("compacted replay accepts before or after, not both")
	}
	if from != "" && after != "" {
		return SessionEventsPage{}, errors.New("compacted replay accepts from or after, not both")
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = defaultSessionReplayMessageLimit
	}
	return h.loadCompactedReplayByTime(ctx, ownerUserID, sessionID, limit, before, after, from, opts.Full)
}

// LoadBotRailPage 岗位时间线轮摘要页：与 compact 同一窗口，只投影标题/导语/结果。
func (h *SessionHistory) LoadBotRailPage(ctx context.Context, ownerUserID, sessionID string, opts CompactedReplayPageOptions) (BotRailPage, error) {
	page, err := h.LoadCompactedReplayPage(ctx, ownerUserID, sessionID, opts)
	if err != nil {
		return BotRailPage{}, err
	}
	return BotRailPage{
		Entries:      ProjectBotRail(page.Messages),
		HasMore:      page.HasMore,
		NextBefore:   page.NextBefore,
		ContextUsage: page.ContextUsage,
		MessageCount: page.MessageCount,
	}, nil
}

// RecentTurnBoundaryEnvelopes 最近若干条回合边界事件（turn.terminal / session.meta），按时间先后返回。
// 这些信封带累计用量与 Context 占用，读它们就够回答「这一轮花了多少、占了多满」。
func (h *SessionHistory) RecentTurnBoundaryEnvelopes(ctx context.Context, ownerUserID, sessionID string, limit int) ([]wsx.Envelope, error) {
	if h == nil || h.store == nil {
		return nil, errors.New("session history store is not initialized")
	}
	ownerUserID = strings.TrimSpace(ownerUserID)
	sessionID = strings.TrimSpace(sessionID)
	if ownerUserID == "" {
		return nil, errors.New("session history requires owner user id")
	}
	if sessionID == "" {
		return nil, errors.New("session history requires session id")
	}
	owned, err := h.store.SessionOwnedByUser(ctx, sessionID, ownerUserID)
	if err != nil {
		return nil, err
	}
	if !owned {
		return nil, sql.ErrNoRows
	}
	payloads, err := h.store.ListRecentTurnBoundaryPayloads(ctx, sessionID, limit)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(payloads)-1; i < j; i, j = i+1, j-1 {
		payloads[i], payloads[j] = payloads[j], payloads[i]
	}
	return decodeSessionPayloads(payloads)
}

// loadCompactedReplayByTime 按本代开工墙钟取一页最终消息；compact 后 index 回落也不乱序。
func (h *SessionHistory) loadCompactedReplayByTime(
	ctx context.Context,
	ownerUserID, sessionID string,
	limit int,
	before, after, from string,
	full bool,
) (SessionEventsPage, error) {
	// MessageCount 用 max(index)+1：走表达式索引，避免再扫一遍全量槽位；直播续写下标也够用。
	maxIdx, err := h.store.MaxMainSessionDeltaIndex(ctx, sessionID)
	if err != nil {
		return SessionEventsPage{}, err
	}
	if maxIdx < 0 {
		return SessionEventsPage{Compact: true, MessageCount: 0}, nil
	}
	total := maxIdx + 1
	rows, hasMore, nextBefore, nextAfter, err := h.store.ListMainSessionDeltaPageByTime(ctx, sessionID, limit, before, after, from, !full)
	if err != nil {
		return SessionEventsPage{}, err
	}
	raw := make([]string, 0, len(rows))
	for _, row := range rows {
		raw = append(raw, row.Payload)
	}
	slots, err := decodeDeltaSlots(raw)
	if err != nil {
		return SessionEventsPage{}, err
	}
	// decode 顺序与 rows 一致；用本代 message_added 墙钟覆盖 Timestamp，供普通会话与 bot 轨排序。
	for i := range slots {
		if i >= len(rows) {
			break
		}
		if ts, perr := time.Parse(time.RFC3339Nano, rows[i].CreatedAt); perr == nil {
			slots[i].Timestamp = ts
		} else if ts, perr := time.Parse(time.RFC3339, rows[i].CreatedAt); perr == nil {
			slots[i].Timestamp = ts
		}
	}
	messages := CompactSlotsToHistoryMessages(slots)
	for i := range messages {
		if i >= len(rows) {
			break
		}
		if cursor := encodeReplayTimeCursor(rows[i].CreatedAt, rows[i].ID); cursor != "" {
			messages[i]["cursor"] = cursor
		}
	}
	if !full {
		SlimHistoryMessagesForWire(messages)
	}
	page := SessionEventsPage{
		Messages:     messages,
		Units:        AggregateTimelineUnits(messages, sessionID),
		HasMore:      hasMore,
		NextBefore:   nextBefore,
		NextAfter:    nextAfter,
		MessageCount: total,
		Compact:      true,
	}
	if usage := h.recentContextUsage(ctx, ownerUserID, sessionID, slots); usage != nil {
		page.ContextUsage = usage
	}
	return page, nil
}

// recentContextUsage 优先取最近回合边界里带分类明细的 session.meta contextUsage，
// 窗口内没有明细时退回本页 delta 的廉价总量。
func (h *SessionHistory) recentContextUsage(ctx context.Context, ownerUserID, sessionID string, slots []compactedReplaySlot) any {
	envelopes, err := h.RecentTurnBoundaryEnvelopes(ctx, ownerUserID, sessionID, compactedReplayUsageWindow)
	if err == nil {
		if detailed := lastDetailedContextUsage(envelopes); detailed != nil {
			return detailed
		}
	}
	return LastHistoryContextUsage(slots)
}

// rebuildCompactedReplayPage 按全量事件重建后再分页，覆盖下标会前移的会话。
func (h *SessionHistory) rebuildCompactedReplayPage(
	ctx context.Context,
	sessionID string,
	limit int,
	before, after string,
) (SessionEventsPage, error) {
	records, err := h.store.ListSessionEvents(ctx, sessionID)
	if err != nil {
		return SessionEventsPage{}, err
	}
	byRun, err := rebuildCompactedReplaySlotsByRun(records)
	if err != nil {
		return SessionEventsPage{}, err
	}
	for runID, slots := range byRun {
		byRun[runID] = nonEmptyReplaySlots(slots)
	}
	mainSlots := byRun["main"]
	total := len(mainSlots)
	start, end, hasMore, err := sliceCompactedReplayRange(total, limit, before, after)
	if err != nil {
		return SessionEventsPage{}, err
	}
	pageSlots := mainSlots[start:end]
	messages := CompactSlotsToHistoryMessages(pageSlots)
	page := SessionEventsPage{
		Records:       records,
		Messages:      messages,
		HasMore:       hasMore,
		MessageCount:  total,
		RawEventCount: len(records),
		Compact:       true,
	}
	if usage := ResolveHistoryContextUsage(records, pageSlots); usage != nil {
		page.ContextUsage = usage
	}
	if end > start {
		page.NextBefore = strconv.Itoa(start)
		page.NextAfter = strconv.Itoa(end - 1)
	}
	return page, nil
}

// sliceCompactedReplayRange 按消息下标计算分页窗口；默认取最近一页。
func sliceCompactedReplayRange(total, limit int, before, after string) (start, end int, hasMore bool, err error) {
	if total <= 0 {
		return 0, 0, false, nil
	}
	if limit <= 0 {
		return 0, 0, false, errors.New("compacted replay requires positive limit")
	}
	before = strings.TrimSpace(before)
	after = strings.TrimSpace(after)
	switch {
	case before != "":
		upper, parseErr := strconv.Atoi(before)
		if parseErr != nil || upper < 0 {
			return 0, 0, false, errors.New("compacted replay before must be a non-negative message index")
		}
		if upper > total {
			upper = total
		}
		start = upper - limit
		if start < 0 {
			start = 0
		}
		end = upper
		hasMore = start > 0
	case after != "":
		lower, parseErr := strconv.Atoi(after)
		if parseErr != nil || lower < -1 {
			return 0, 0, false, errors.New("compacted replay after must be a message index")
		}
		start = lower + 1
		if start < 0 {
			start = 0
		}
		if start > total {
			start = total
		}
		end = start + limit
		if end > total {
			end = total
		}
		hasMore = end < total
	default:
		start = total - limit
		if start < 0 {
			start = 0
		}
		end = total
		hasMore = start > 0
	}
	return start, end, hasMore, nil
}

// 会话标题来源（sessions.title_source）。
const (
	// TitleSourceUser 表示用户显式改名：AI 标题永不覆盖。
	TitleSourceUser = "user"
	// TitleSourceAI 表示模型生成的标题（含历史数据里的空来源）。
	TitleSourceAI = "ai"
	// TitleSourceFallback 表示标题模型不可用时的首条提问清洗截断：允许后续 AI 标题覆盖。
	TitleSourceFallback = "fallback"
)

const sessionTitleMaxRunes = 24

// NormalizeTitleSource 收敛标题来源取值：未知来源一律按 AI 标题处理。
func NormalizeTitleSource(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case TitleSourceUser:
		return TitleSourceUser
	case TitleSourceFallback:
		return TitleSourceFallback
	default:
		return TitleSourceAI
	}
}

// 编号/列表开头：思考草稿被误写成标题的典型特征。
var titleLooksLikeDraftPattern = regexp.MustCompile(`^\s*(?:\d+[.、)）]|[-*•·])\s*`)

// SessionTitleNeedsRepair 判断存量标题是否是被误写的脏数据（模型思考草稿、超长原文片段…）。
// 业务语义：这类标题允许 AI 重新生成覆盖；合格标题保持稳定，不随每轮重写。
func SessionTitleNeedsRepair(title string) bool {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return true
	}
	if utf8.RuneCountInString(trimmed) > sessionTitleMaxRunes {
		return true
	}
	if strings.ContainsAny(trimmed, "\r\n") {
		return true
	}
	if strings.Contains(trimmed, "**") || strings.ContainsAny(trimmed, "#`") {
		return true
	}
	// 占位符/模板残留（模型照抄提示词）：例如 "<标题>」 这是标题"。
	if strings.ContainsAny(trimmed, "<>「」《》【】") {
		return true
	}
	return titleLooksLikeDraftPattern.MatchString(trimmed)
}

// SessionTitleSettled 判断会话标题是否已定：用户改过名，或已有合格的 AI 标题。
// 已定的会话 SetSessionAiTitle 不会再写入，调用方据此省掉标题模型调用。
func (s *Store) SessionTitleSettled(ctx context.Context, sessionID string) (bool, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return false, nil
	}
	var title, source string
	err := s.queryRow(ctx, `SELECT title, COALESCE(title_source, '') FROM sessions WHERE id = $1`, sessionID).
		Scan(&title, &source)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	switch NormalizeTitleSource(source) {
	case TitleSourceUser:
		return true, nil
	case TitleSourceFallback:
		return false, nil
	}
	return !SessionTitleNeedsRepair(title), nil
}

// SetSessionAiTitle 写入 LLM 生成的会话标题。
// - title_source = 'user'：用户改过，永不覆盖；
// - 已有合格标题：保持稳定，不随每轮重写（兜底标题允许被正式 AI 标题覆盖）；
// - title 为空或 SessionTitleNeedsRepair：允许写入，用来修复历史脏标题。
// 返回是否实际写入（false 表示保留原值或会话不存在）。
func (s *Store) SetSessionAiTitle(ctx context.Context, sessionID, title, source string) (bool, error) {
	sessionID = strings.TrimSpace(sessionID)
	title = textutil.SanitizeUTF8(strings.TrimSpace(title))
	if sessionID == "" {
		return false, errors.New("set session ai title requires session id")
	}
	if title == "" {
		return false, nil
	}
	source = NormalizeTitleSource(source)
	if source == TitleSourceUser {
		// 该入口只写模型/兜底标题，用户改名走独立入口。
		source = TitleSourceAI
	}
	var currentTitle string
	var currentSource string
	err := s.queryRow(ctx, `SELECT title, COALESCE(title_source, '') FROM sessions WHERE id = $1`, sessionID).
		Scan(&currentTitle, &currentSource)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	currentSource = NormalizeTitleSource(currentSource)
	if currentSource == TitleSourceUser {
		return false, nil
	}
	if existing := strings.TrimSpace(currentTitle); existing != "" && !SessionTitleNeedsRepair(existing) {
		upgradeAllowed := source == TitleSourceAI && currentSource == TitleSourceFallback
		if !upgradeAllowed {
			return false, nil
		}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	// title = $5 是乐观并发保护：读到的值与写入时不一致（用户刚改名/别的标题已写入）就不覆盖。
	res, err := s.exec(ctx, `UPDATE sessions SET title = $2, title_source = $3, updated_at = $4
		WHERE id = $1 AND COALESCE(title_source, '') <> $6 AND title = $5 AND title <> $2`,
		sessionID, title, source, now, currentTitle, TitleSourceUser)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// EnsureSessionTitle 空标题时写入；用户改过的名称不覆盖。
func (s *Store) EnsureSessionTitle(ctx context.Context, ownerUserID, sessionID, title string) error {
	ownerUserID, sessionID, title = strings.TrimSpace(ownerUserID), strings.TrimSpace(sessionID), strings.TrimSpace(title)
	if ownerUserID == "" || sessionID == "" || title == "" {
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.exec(ctx, `UPDATE sessions SET title = $1, title_source = $2, updated_at = $3
		WHERE id = $4 AND owner_user_id = $5 AND BTRIM(title) = '' AND COALESCE(title_source, '') <> $2`,
		title, TitleSourceUser, now, sessionID, ownerUserID)
	return err
}

// EnsureSessionFirstPrompt 空 first_prompt 时写入首条提问（建会话时已知正文，列表立刻可作标题兜底）。
func (s *Store) EnsureSessionFirstPrompt(ctx context.Context, ownerUserID, sessionID, firstPrompt string) error {
	ownerUserID, sessionID = strings.TrimSpace(ownerUserID), strings.TrimSpace(sessionID)
	firstPrompt = trimSummaryText(normalizeSummaryText(firstPrompt), 200)
	if ownerUserID == "" || sessionID == "" || firstPrompt == "" {
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.exec(ctx, `UPDATE sessions SET first_prompt = $1, updated_at = $2
		WHERE id = $3 AND owner_user_id = $4 AND first_prompt = ''`,
		firstPrompt, now, sessionID, ownerUserID)
	return err
}

// UpsertSessionSummaryFromEnvelope 将最新事件投影到 sessions 摘要（事件历史 API 用）。
// 产品任务标题权威在 tasks.title；此处 sessions.title 仅为派生缓存，不回写任务表。
// ownerUserID 从 envelope.OwnerUserID 取，由调用方在 channel 层填入。
func (s *Store) UpsertSessionSummaryFromEnvelope(ctx context.Context, envelope wsx.Envelope) error {
	return s.upsertSessionSummaryFromEnvelope(ctx, envelope, true)
}

func (s *Store) upsertSessionSummaryFromEnvelope(ctx context.Context, envelope wsx.Envelope, bumpEventCount bool) error {
	ownerUserID := strings.TrimSpace(envelope.OwnerUserID)
	sessionID := strings.TrimSpace(envelope.SessionID)
	if ownerUserID == "" {
		return errors.New("session summary requires owner user id")
	}
	if sessionID == "" {
		return errors.New("session summary requires session id")
	}
	createdAt := envelope.Timestamp.Format(time.RFC3339Nano)
	updatedAt := createdAt
	title, titleSource := titleFromEnvelope(envelope)
	title = textutil.SanitizeUTF8(title)
	firstPrompt := textutil.SanitizeUTF8(firstPromptFromEnvelope(envelope))
	lastError := textutil.SanitizeUTF8(errorFromEnvelope(envelope))
	status := statusFromEnvelope(envelope)
	eventCountExpr := "sessions.event_count + 1"
	if !bumpEventCount {
		eventCountExpr = "sessions.event_count"
	}
	_, err := s.exec(ctx, `INSERT INTO sessions (id, owner_user_id, status, title, title_source, first_prompt, event_count, last_error, created_at, updated_at)
		VALUES ($1, $2, CASE WHEN $3 <> '' THEN $3 ELSE 'idle' END, $4, $5, $6, 1, $7, $8, $9)
		ON CONFLICT(id) DO UPDATE SET
			owner_user_id = excluded.owner_user_id,
			status = CASE WHEN $3 <> '' THEN $3 ELSE sessions.status END,
			title = CASE WHEN excluded.title != '' AND COALESCE(sessions.title_source, '') <> 'user' THEN excluded.title ELSE sessions.title END,
			title_source = CASE WHEN excluded.title != '' AND COALESCE(sessions.title_source, '') <> 'user' THEN excluded.title_source ELSE sessions.title_source END,
			first_prompt = CASE WHEN sessions.first_prompt = '' AND excluded.first_prompt != '' THEN excluded.first_prompt ELSE sessions.first_prompt END,
			event_count = `+eventCountExpr+`,
			last_error = excluded.last_error,
			updated_at = excluded.updated_at`,
		sessionID, ownerUserID, status, title, titleSource, firstPrompt, lastError, createdAt, updatedAt)
	return err
}

// titleFromEnvelope 只认显式标题字段：customTitle=用户改名，aiTitle=模型生成。
// 不再抓取通用 "title"/"summary"——permission.request / cursor task 等事件里同名键会把
// 会话标题写成 "AskUserQuestion"、子任务描述之类的无关文本。
func titleFromEnvelope(envelope wsx.Envelope) (string, string) {
	data, ok := envelope.Data.(map[string]any)
	if !ok {
		return "", ""
	}
	if value := strings.TrimSpace(stringValue(data["customTitle"])); value != "" {
		return value, TitleSourceUser
	}
	if value := strings.TrimSpace(stringValue(data["aiTitle"])); value != "" {
		return value, TitleSourceAI
	}
	return "", ""
}

func firstPromptFromEnvelope(envelope wsx.Envelope) string {
	switch envelope.Type {
	case "item.started", "item.completed", "conversation.delta":
	default:
		return ""
	}
	data, ok := envelope.Data.(map[string]any)
	if !ok {
		return ""
	}
	message, ok := data["message"].(map[string]any)
	if !ok {
		return ""
	}
	kind := strings.TrimSpace(stringValue(data["itemKind"]))
	if kind == "" {
		kind = strings.TrimSpace(stringValue(message["type"]))
	}
	if kind != "user" {
		return ""
	}
	return trimSummaryText(messageBodyText(message), 200)
}

func errorFromEnvelope(envelope wsx.Envelope) string {
	if envelope.Type != "session.error" {
		return ""
	}
	data, ok := envelope.Data.(map[string]any)
	if !ok {
		return ""
	}
	return strings.TrimSpace(stringValue(data["message"]))
}

func statusFromEnvelope(envelope wsx.Envelope) string {
	switch envelope.Type {
	case "session.error":
		return SessionStatusFailed
	case "turn.terminal":
		data, ok := envelope.Data.(map[string]any)
		if !ok {
			return SessionStatusIdle
		}
		switch strings.TrimSpace(stringValue(data["status"])) {
		case "failed":
			return SessionStatusFailed
		case "cancelled", "canceled":
			// 停机取消保持 running，由 MarkSessionTurnIdle 写用户停止。
			return ""
		default:
			return SessionStatusIdle
		}
	default:
		return ""
	}
}

func messageBodyText(message map[string]any) string {
	body, _ := message["message"].(map[string]any)
	if body == nil {
		return ""
	}
	switch content := body["content"].(type) {
	case string:
		return normalizeSummaryText(content)
	case []any:
		parts := []string{}
		for _, item := range content {
			block, _ := item.(map[string]any)
			if block == nil || strings.TrimSpace(stringValue(block["type"])) == "tool_result" {
				continue
			}
			if text := strings.TrimSpace(stringValue(block["text"])); text != "" {
				parts = append(parts, text)
			}
		}
		return normalizeSummaryText(strings.Join(parts, " "))
	default:
		raw, _ := json.Marshal(content)
		return normalizeSummaryText(string(raw))
	}
}

func normalizeSummaryText(text string) string {
	return textutil.SanitizeUTF8(strings.TrimSpace(strings.Join(strings.Fields(text), " ")))
}

func trimSummaryText(text string, limit int) string {
	return textutil.TruncateRunes(text, limit)
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}
