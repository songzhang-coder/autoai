package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"autoai/agent/internal/common/wsx"
)

// BotImMessage 助手本尊 IM 气泡（与 HostBotImPane / listMessages 对齐）。
type BotImMessage struct {
	ID    string         `json:"id"`
	Role  string         `json:"role"`
	Type  string         `json:"type"`
	Text  string         `json:"text,omitempty"`
	Media map[string]any `json:"media,omitempty"`
	Meta  map[string]any `json:"meta,omitempty"`
	At    string         `json:"at,omitempty"`
}

// BotImPage 助手 IM 历史一页。
type BotImPage struct {
	Messages   []BotImMessage `json:"messages"`
	HasMore    bool           `json:"hasMore"`
	NextBefore string         `json:"nextBefore"`
}

// LoadBotImPage 读独立 bot_im_messages：SQL 末尾分页（before + limit），不扫 session_events。
// 某会话首次访问若尚未 sync，从旧 session_events 一次性灌表后再分页。
func (h *SessionHistory) LoadBotImPage(ctx context.Context, ownerUserID, sessionID string, limit int, before string) (BotImPage, error) {
	if h == nil || h.store == nil {
		return BotImPage{}, errors.New("session history store is not initialized")
	}
	ownerUserID = strings.TrimSpace(ownerUserID)
	sessionID = strings.TrimSpace(sessionID)
	if ownerUserID == "" {
		return BotImPage{}, errors.New("session history requires owner user id")
	}
	if sessionID == "" {
		return BotImPage{}, errors.New("session history requires session id")
	}
	owned, err := h.store.SessionOwnedByUser(ctx, sessionID, ownerUserID)
	if err != nil {
		return BotImPage{}, err
	}
	if !owned {
		return BotImPage{}, sql.ErrNoRows
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	if err := h.store.EnsureBotImSynced(ctx, ownerUserID, sessionID); err != nil {
		return BotImPage{}, err
	}
	return h.store.ListBotImPage(ctx, sessionID, limit, before)
}

// ListBotImPage 按 created_at 倒序取一页，再翻成时间正序返回。
func (s *Store) ListBotImPage(ctx context.Context, sessionID string, limit int, before string) (BotImPage, error) {
	sessionID = strings.TrimSpace(sessionID)
	before = strings.TrimSpace(before)
	if sessionID == "" {
		return BotImPage{}, errors.New("list bot im requires session id")
	}
	if limit <= 0 {
		limit = 100
	}
	fetch := limit + 1
	var (
		rows *sql.Rows
		err  error
	)
	if before == "" {
		rows, err = s.query(ctx, `SELECT id, role, msg_type, text, media_json, meta_json, created_at
			FROM bot_im_messages
			WHERE session_id = $1
			ORDER BY created_at DESC, id DESC
			LIMIT $2`, sessionID, fetch)
	} else {
		rows, err = s.query(ctx, `SELECT id, role, msg_type, text, media_json, meta_json, created_at
			FROM bot_im_messages
			WHERE session_id = $1
			  AND (
			    created_at < (SELECT created_at FROM bot_im_messages WHERE id = $2 AND session_id = $1)
			    OR (
			      created_at = (SELECT created_at FROM bot_im_messages WHERE id = $2 AND session_id = $1)
			      AND id < $2
			    )
			  )
			ORDER BY created_at DESC, id DESC
			LIMIT $3`, sessionID, before, fetch)
	}
	if err != nil {
		return BotImPage{}, err
	}
	defer rows.Close()
	desc, err := scanBotImMessages(rows)
	if err != nil {
		return BotImPage{}, err
	}
	hasMore := len(desc) > limit
	if hasMore {
		desc = desc[:limit]
	}
	nextBefore := ""
	if hasMore && len(desc) > 0 {
		nextBefore = desc[len(desc)-1].ID
	}
	// desc 为新→旧；UI 要旧→新。
	page := make([]BotImMessage, 0, len(desc))
	for i := len(desc) - 1; i >= 0; i-- {
		page = append(page, desc[i])
	}
	if page == nil {
		page = []BotImMessage{}
	}
	return BotImPage{Messages: page, HasMore: hasMore, NextBefore: nextBefore}, nil
}

func scanBotImMessages(rows *sql.Rows) ([]BotImMessage, error) {
	out := make([]BotImMessage, 0)
	for rows.Next() {
		var (
			id, role, msgType, text, mediaRaw, metaRaw, createdAt string
		)
		if err := rows.Scan(&id, &role, &msgType, &text, &mediaRaw, &metaRaw, &createdAt); err != nil {
			return nil, err
		}
		msg := BotImMessage{
			ID:   strings.TrimSpace(id),
			Role: strings.TrimSpace(role),
			Type: strings.TrimSpace(msgType),
			Text: text,
			At:   strings.TrimSpace(createdAt),
		}
		if raw := strings.TrimSpace(mediaRaw); raw != "" && raw != "{}" && raw != "null" {
			media := map[string]any{}
			if json.Unmarshal([]byte(raw), &media) == nil && len(media) > 0 {
				msg.Media = media
			}
		}
		if raw := strings.TrimSpace(metaRaw); raw != "" && raw != "{}" && raw != "null" {
			meta := map[string]any{}
			if json.Unmarshal([]byte(raw), &meta) == nil && len(meta) > 0 {
				msg.Meta = meta
			}
		}
		out = append(out, msg)
	}
	return out, rows.Err()
}

// MarkFormReplyAnswered 把这次会话表单标成已处理。
// 回放读 bot_im_messages；channel.reply 事件同步写下 answered，之后再投影仍是已处理。
func (s *Store) MarkFormReplyAnswered(ctx context.Context, sessionID, callID string) error {
	if s == nil {
		return errors.New("store is not initialized")
	}
	sessionID = strings.TrimSpace(sessionID)
	callID = strings.TrimSpace(callID)
	if sessionID == "" || callID == "" {
		return errors.New("form reply requires session id and call id")
	}
	msgID := "reply-form:" + sessionID + ":" + callID
	res, err := s.exec(ctx, `UPDATE bot_im_messages
		SET meta_json = jsonb_set(COALESCE(meta_json, '{}'::jsonb), '{answered}', 'true'::jsonb, true)
		WHERE session_id = $1 AND id = $2 AND msg_type = 'form'`, sessionID, msgID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("form reply %s is not in bot im", msgID)
	}
	_, err = s.exec(ctx, `UPDATE session_events
		SET payload_json = jsonb_set(payload_json, '{data,answered}', 'true'::jsonb, true)
		WHERE session_id = $1
		  AND event_type = 'channel.reply'
		  AND payload_json #>> '{data,kind}' = 'form'
		  AND payload_json #>> '{data,callId}' = $2`, sessionID, callID)
	return err
}

// UpsertBotImMessage 写入一条 IM 气泡；同 id 覆盖（item.completed 合并场景）。
func (s *Store) UpsertBotImMessage(ctx context.Context, sessionID, botID string, msg BotImMessage) error {
	sessionID = strings.TrimSpace(sessionID)
	id := strings.TrimSpace(msg.ID)
	if sessionID == "" || id == "" {
		return errors.New("bot im message requires session id and id")
	}
	role := strings.TrimSpace(msg.Role)
	if role == "" {
		role = "assistant"
	}
	msgType := strings.TrimSpace(msg.Type)
	if msgType == "" {
		msgType = "text"
	}
	at := strings.TrimSpace(msg.At)
	if at == "" {
		at = time.Now().UTC().Format(time.RFC3339Nano)
	}
	mediaJSON, err := json.Marshal(msg.Media)
	if err != nil {
		return err
	}
	if msg.Media == nil {
		mediaJSON = []byte("{}")
	}
	metaJSON, err := json.Marshal(msg.Meta)
	if err != nil {
		return err
	}
	if msg.Meta == nil {
		metaJSON = []byte("{}")
	}
	return s.Exec(ctx, `INSERT INTO bot_im_messages
		(id, session_id, bot_id, role, msg_type, text, media_json, meta_json, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8::jsonb, $9)
		ON CONFLICT (id) DO UPDATE SET
			session_id = excluded.session_id,
			bot_id = CASE WHEN excluded.bot_id <> '' THEN excluded.bot_id ELSE bot_im_messages.bot_id END,
			role = excluded.role,
			msg_type = excluded.msg_type,
			text = excluded.text,
			media_json = excluded.media_json,
			meta_json = excluded.meta_json,
			created_at = excluded.created_at`,
		id, sessionID, strings.TrimSpace(botID), role, msgType, msg.Text, string(mediaJSON), string(metaJSON), at)
}

// MaterializeBotImFromEnvelope 把 channel.reply / 用户开口 / 醒来等信封写入独立 IM 表。
func (s *Store) MaterializeBotImFromEnvelope(ctx context.Context, envelope wsx.Envelope) error {
	if s == nil {
		return errors.New("store is not initialized")
	}
	sessionID := strings.TrimSpace(envelope.SessionID)
	typ := strings.TrimSpace(envelope.Type)
	if sessionID == "" {
		return nil
	}
	switch typ {
	case "channel.reply", "item.completed":
	default:
		// voice.utterance 只走控制面给通话页签，不落 bot_im。
		return nil
	}
	owner := strings.TrimSpace(envelope.OwnerUserID)
	botID := ""
	if owner != "" {
		if id, err := s.SessionBotID(ctx, owner, sessionID); err == nil {
			botID = id
		}
	}
	payload, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	createdAt := envelope.Timestamp.Format(time.RFC3339Nano)
	if envelope.Timestamp.IsZero() {
		createdAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	rows := []SessionEventRecord{{
		ID:          strings.TrimSpace(envelope.EventID),
		SessionID:   sessionID,
		EventType:   typ,
		PayloadJSON: string(payload),
		CreatedAt:   createdAt,
	}}
	for _, msg := range ProjectBotIm(sessionID, rows) {
		if err := s.UpsertBotImMessage(ctx, sessionID, botID, msg); err != nil {
			return err
		}
	}
	return nil
}

// EnsureBotImSynced 首次把旧 session_events 投影灌进 bot_im_messages；之后只读 IM 表。
func (s *Store) EnsureBotImSynced(ctx context.Context, ownerUserID, sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil
	}
	var marker string
	err := s.queryRow(ctx, `SELECT session_id FROM bot_im_sync WHERE session_id = $1`, sessionID).Scan(&marker)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	botID := ""
	if owner := strings.TrimSpace(ownerUserID); owner != "" {
		if id, bidErr := s.SessionBotID(ctx, owner, sessionID); bidErr == nil {
			botID = id
		}
	}
	rows, err := s.ListBotImSourceEvents(ctx, sessionID)
	if err != nil {
		return err
	}
	// 一次性 sync：首条 channel.reply 之前的助手正文也从 item.completed 灌进 IM
	//（Reply 出现前，对用户说话就落在 transcript 的 assistant 条上）。
	for _, msg := range ProjectBotImForSync(sessionID, rows) {
		if err := s.UpsertBotImMessage(ctx, sessionID, botID, msg); err != nil {
			return err
		}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return s.Exec(ctx, `INSERT INTO bot_im_sync (session_id, synced_at) VALUES ($1, $2)
		ON CONFLICT (session_id) DO NOTHING`, sessionID, now)
}

// ListBotImSourceEvents 仅供一次性 sync：拉 IM 投影所需事件。
func (s *Store) ListBotImSourceEvents(ctx context.Context, sessionID string) ([]SessionEventRecord, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, errors.New("list bot im events requires session id")
	}
	rows, err := s.query(ctx, `SELECT id, session_id, event_type, payload_json, created_at
		FROM session_events
		WHERE session_id = $1 AND event_type IN ('channel.reply', 'item.completed')
		ORDER BY created_at ASC, id ASC`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSessionEventRecords(rows)
}

// ProjectBotIm 把 channel.reply / item.completed 收成 IM 气泡；助手正文只认 channel.reply。
// 实时物化走这条：item.completed 的 assistant 条不进 IM（避免与 Reply / 内心独白重复）。
func ProjectBotIm(sessionID string, rows []SessionEventRecord) []BotImMessage {
	return projectBotIm(sessionID, rows, "")
}

// ProjectBotImForSync 一次性灌表：首条 channel.reply 之前的 assistant item.completed 也收成助手气泡。
// 无 Reply 时整段 transcript 助手正文都算历史对用户说话。
func ProjectBotImForSync(sessionID string, rows []SessionEventRecord) []BotImMessage {
	legacyBefore := botImLegacyAssistantBefore(rows)
	return projectBotIm(sessionID, rows, legacyBefore)
}

func botImLegacyAssistantBefore(rows []SessionEventRecord) string {
	before := ""
	foundReply := false
	for _, row := range rows {
		typ := strings.TrimSpace(row.EventType)
		if typ == "" {
			payload := map[string]any{}
			if raw := strings.TrimSpace(row.PayloadJSON); raw != "" {
				_ = json.Unmarshal([]byte(raw), &payload)
			}
			typ = strings.TrimSpace(stringFromAny(payload["type"]))
		}
		if typ != "channel.reply" {
			continue
		}
		foundReply = true
		at := botImEventAt(row)
		if at == "" {
			continue
		}
		if before == "" || at < before {
			before = at
		}
	}
	if !foundReply {
		// 尚未出现 Reply：整段历史助手正文都迁进 IM。
		return "9999-12-31T23:59:59Z"
	}
	return before
}

func botImEventAt(row SessionEventRecord) string {
	payload := map[string]any{}
	if raw := strings.TrimSpace(row.PayloadJSON); raw != "" {
		_ = json.Unmarshal([]byte(raw), &payload)
	}
	at := strings.TrimSpace(stringFromAny(payload["ts"]))
	if at == "" {
		at = strings.TrimSpace(stringFromAny(payload["timestamp"]))
	}
	if at == "" {
		at = strings.TrimSpace(row.CreatedAt)
	}
	return at
}

func projectBotIm(sessionID string, rows []SessionEventRecord, legacyAssistantBefore string) []BotImMessage {
	sessionID = strings.TrimSpace(sessionID)
	legacyAssistantBefore = strings.TrimSpace(legacyAssistantBefore)
	out := make([]BotImMessage, 0)
	seen := map[string]struct{}{}
	push := func(msg BotImMessage) {
		id := strings.TrimSpace(msg.ID)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out = append(out, msg)
	}
	for _, row := range rows {
		payload := map[string]any{}
		if raw := strings.TrimSpace(row.PayloadJSON); raw != "" {
			_ = json.Unmarshal([]byte(raw), &payload)
		}
		typ := strings.TrimSpace(row.EventType)
		if typ == "" {
			typ = strings.TrimSpace(stringFromAny(payload["type"]))
		}
		data, _ := payload["data"].(map[string]any)
		if data == nil {
			data = map[string]any{}
		}
		at := strings.TrimSpace(stringFromAny(payload["ts"]))
		if at == "" {
			at = strings.TrimSpace(stringFromAny(payload["timestamp"]))
		}
		if at == "" {
			at = strings.TrimSpace(row.CreatedAt)
		}
		switch typ {
		case "channel.reply":
			if msg, ok := projectBotImReply(sessionID, data, at); ok {
				push(msg)
			}
		case "item.completed":
			if msg, ok := projectBotImItem(sessionID, data, at, legacyAssistantBefore); ok {
				push(msg)
			}
		}
	}
	return out
}

func projectBotImReply(sessionID string, data map[string]any, at string) (BotImMessage, bool) {
	kind := strings.ToLower(strings.TrimSpace(stringFromAny(data["kind"])))
	switch kind {
	case "text":
		text := strings.TrimSpace(stringFromAny(data["text"]))
		if text == "" {
			return BotImMessage{}, false
		}
		lead := text
		if len([]rune(lead)) > 80 {
			lead = string([]rune(lead)[:80])
		}
		return BotImMessage{
			ID:   "reply-text:" + sessionID + ":" + at + ":" + lead,
			Role: "assistant",
			Type: "text",
			Text: text,
			At:   at,
		}, true
	case "form":
		callID := strings.TrimSpace(stringFromAny(data["callId"]))
		if callID == "" {
			return BotImMessage{}, false
		}
		title := strings.TrimSpace(stringFromAny(data["title"]))
		if title == "" {
			title = "提问"
		}
		questions := data["questions"]
		if questions == nil {
			questions = []any{}
		}
		meta := map[string]any{
			"title":     title,
			"callId":    callID,
			"questions": questions,
		}
		if boolFromAny(data["answered"]) {
			meta["answered"] = true
		}
		return BotImMessage{
			ID:   "reply-form:" + sessionID + ":" + callID,
			Role: "assistant",
			Type: "form",
			Text: title,
			Meta: meta,
			At:   at,
		}, true
	case "image", "video", "audio", "file":
		path := strings.TrimSpace(stringFromAny(data["absPath"]))
		if path == "" {
			path = strings.TrimSpace(stringFromAny(data["path"]))
		}
		if path == "" {
			return BotImMessage{}, false
		}
		name := strings.TrimSpace(stringFromAny(data["title"]))
		if name == "" {
			name = strings.TrimSpace(stringFromAny(data["name"]))
		}
		if name == "" {
			name = path
		}
		mime := strings.TrimSpace(stringFromAny(data["mime"]))
		msgType := botImMediaType(kind, mime, name)
		media := map[string]any{"path": path, "name": name, "mime": mime}
		if size, ok := data["size"]; ok {
			media["bytes"] = size
		}
		return BotImMessage{
			ID:    "reply-media:" + sessionID + ":" + kind + ":" + path + ":" + at,
			Role:  "assistant",
			Type:  msgType,
			Text:  name,
			Media: media,
			At:    at,
		}, true
	default:
		return BotImMessage{}, false
	}
}

func projectBotImItem(sessionID string, data map[string]any, at, legacyAssistantBefore string) (BotImMessage, bool) {
	msg, _ := data["message"].(map[string]any)
	if msg == nil {
		msg = map[string]any{}
	}
	itemKind := strings.TrimSpace(stringFromAny(data["itemKind"]))
	// 工具条即便误盖了 beat 也不进 IM；真正的 wake/dream/resume 只来自 itemKind=user。
	if itemKind == "tool_use" || itemKind == "tool_result" {
		return BotImMessage{}, false
	}
	if historyMessageIsToolPayload(msg) {
		return BotImMessage{}, false
	}
	text := historyMessagePlainText(msg)
	beat := strings.TrimSpace(stringFromAny(data["beat"]))
	scheduled := boolFromAny(data["scheduledTrigger"])
	indexKey := strings.TrimSpace(stringFromAny(data["index"]))
	if indexKey == "" {
		indexKey = at
	}
	if scheduled || beat != "" || looksLikeWakePrompt(text) {
		if text == "" && beat == "" {
			return BotImMessage{}, false
		}
		if beat == "" && looksLikeWakePrompt(text) {
			beat = "wake"
		}
		return BotImMessage{
			ID:   "notice:" + sessionID + ":" + indexKey,
			Role: "notice",
			Type: "notice",
			Text: text,
			Meta: map[string]any{"title": botRailBeatTitle(beat)},
			At:   at,
		}, true
	}
	msgType := historyMessageType(msg)
	if msgType == "" {
		msgType = strings.TrimSpace(stringFromAny(data["itemKind"]))
	}
	if msgType == "user" {
		if text == "" {
			return BotImMessage{}, false
		}
		shown := botImNormalizeUserText(text, boolFromAny(msg["isMeta"]))
		if shown == "" {
			return BotImMessage{}, false
		}
		return BotImMessage{
			ID:   "user:" + sessionID + ":" + indexKey,
			Role: "user",
			Type: "text",
			Text: shown,
			At:   at,
		}, true
	}
	// 历史迁移：Reply 出现前，transcript 里的助手正文就是对用户说的话。
	if msgType == "assistant" && legacyAssistantBefore != "" && text != "" {
		atKey := strings.TrimSpace(at)
		if atKey == "" || atKey >= legacyAssistantBefore {
			return BotImMessage{}, false
		}
		return BotImMessage{
			ID:   "assistant:" + sessionID + ":" + indexKey,
			Role: "assistant",
			Type: "text",
			Text: text,
			At:   at,
		}, true
	}
	return BotImMessage{}, false
}

func botImMediaType(kind, mime, name string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "image":
		return "image"
	case "video":
		return "video"
	case "audio":
		return "voice"
	case "file":
		return "file"
	}
	mime = strings.ToLower(strings.TrimSpace(mime))
	name = strings.ToLower(strings.TrimSpace(name))
	if strings.HasPrefix(mime, "image/") {
		return "image"
	}
	if strings.HasPrefix(mime, "video/") {
		return "video"
	}
	if strings.HasPrefix(mime, "audio/") {
		return "voice"
	}
	return "file"
}

func botImNormalizeUserText(text string, isMeta bool) string {
	if isMeta {
		return ""
	}
	body := strings.TrimSpace(text)
	if body == "" {
		return ""
	}
	if strings.HasPrefix(body, "Base directory for this skill:") {
		return ""
	}
	if strings.Contains(body, "<skill-loaded>") && strings.Contains(body, "</skill-loaded>") {
		stripped := body
		for strings.Contains(stripped, "<skill-loaded>") && strings.Contains(stripped, "</skill-loaded>") {
			start := strings.Index(stripped, "<skill-loaded>")
			end := strings.Index(stripped[start:], "</skill-loaded>")
			if end < 0 {
				break
			}
			end = start + end + len("</skill-loaded>")
			stripped = strings.TrimSpace(stripped[:start] + stripped[end:])
		}
		if stripped == "" {
			return ""
		}
		body = stripped
	}
	return botImCompactFormAnswer(body)
}

func botImCompactFormAnswer(text string) string {
	body := strings.TrimSpace(text)
	if body == "" {
		return body
	}
	lines := strings.Split(body, "\n")
	head := strings.TrimSpace(lines[0])
	if !botImFormAnswerHead(head) {
		return body
	}
	var groups []string
	var cur string
	has := false
	for _, line := range lines[1:] {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "- ") {
			if has {
				groups = append(groups, cur)
			}
			cur = strings.TrimSpace(trim[2:])
			has = true
			continue
		}
		if has {
			cur = cur + "\n" + line
		}
	}
	if has {
		groups = append(groups, cur)
	}
	answers := make([]string, 0, len(groups))
	for _, group := range groups {
		ans := botImGroupAnswer(group)
		if ans != "" {
			answers = append(answers, ans)
		}
	}
	if len(answers) == 0 {
		return head
	}
	var b strings.Builder
	b.WriteString(head)
	for _, ans := range answers {
		b.WriteByte('\n')
		b.WriteString("- ")
		b.WriteString(ans)
	}
	return b.String()
}

func botImFormAnswerHead(line string) bool {
	s := strings.TrimSpace(line)
	if s == "我的回答：" || strings.HasPrefix(s, "我对待决策事项的决定") {
		return true
	}
	return strings.HasPrefix(s, "我对「") && strings.HasSuffix(s, "的回答：")
}

func botImGroupAnswer(segment string) string {
	s := strings.TrimSpace(segment)
	if i := strings.LastIndex(s, "："); i >= 0 {
		return strings.TrimSpace(s[i+len("："):])
	}
	if i := strings.LastIndex(s, ":"); i >= 0 {
		return strings.TrimSpace(s[i+1:])
	}
	return ""
}
