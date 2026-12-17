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

	"github.com/google/uuid"
)

const (
	BotStatusRunning = "running"
	BotStatusPaused  = "paused"

	// WakeBlockAssistant 模型设定块（session.sleep 覆盖写）；插件设定各用通道名 / task:<id> 独立追加。
	WakeBlockAssistant = "assistant"
)

// Bot 用户的一条助手，绑定一条活着的会话；生命字段只写在这一行。
type Bot struct {
	ID           string
	OwnerUserID  string
	Title        string
	SessionID    string
	Status       string
	NextWakeAt   string // 工作钟：一次跟进 / cron / 急件
	WakeText     string
	WakeCron     string // JSON 数组：站立 cron，开轮不清
	AvatarURL    string
	ChannelSlots string // JSON 数组，元素 "plugin/slotId"
	WakeSlots    string // JSON 数组，元素 "plugin/slotId"（唤醒插槽）
	FastMode     bool   // 快速模式：主会话走追加协议；默认 false
	CreatedAt    string
	UpdatedAt    string
}

const botSelectCols = `id, owner_user_id, title, session_id, status, next_wake_at, wake_text, COALESCE(wake_cron, ''), avatar_url, COALESCE(channel_slots, ''), COALESCE(wake_slots, ''), COALESCE(fast_mode, FALSE), created_at, updated_at`

func scanBot(row interface {
	Scan(dest ...any) error
}) (Bot, error) {
	var b Bot
	err := row.Scan(&b.ID, &b.OwnerUserID, &b.Title, &b.SessionID, &b.Status, &b.NextWakeAt, &b.WakeText, &b.WakeCron, &b.AvatarURL, &b.ChannelSlots, &b.WakeSlots, &b.FastMode, &b.CreatedAt, &b.UpdatedAt)
	return b, err
}

// ParseChannelSlots 读 bots.channel_slots JSON 数组。
func ParseChannelSlots(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var decoded []string
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil
	}
	out := make([]string, 0, len(decoded))
	seen := map[string]struct{}{}
	for _, item := range decoded {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

// EncodeChannelSlots 编码插槽列表；空为 ""。
func EncodeChannelSlots(slots []string) string {
	clean := make([]string, 0, len(slots))
	seen := map[string]struct{}{}
	for _, item := range slots {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		clean = append(clean, item)
	}
	if len(clean) == 0 {
		return ""
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return ""
	}
	return string(raw)
}

// ParseWakeSlots 读 bots.wake_slots JSON 数组。
func ParseWakeSlots(raw string) []string {
	return ParseChannelSlots(raw)
}

// EncodeWakeSlots 编码唤醒插槽列表；空为 ""。
func EncodeWakeSlots(slots []string) string {
	return EncodeChannelSlots(slots)
}

// ChannelSlotRef 全局插槽 id：plugin/slotId。
func ChannelSlotRef(plugin, slotID string) string {
	plugin, slotID = strings.TrimSpace(plugin), strings.TrimSpace(slotID)
	if plugin == "" || slotID == "" {
		return ""
	}
	return plugin + "/" + slotID
}

// SplitChannelSlotRef 拆 "plugin/slotId"；不合规则空。
func SplitChannelSlotRef(ref string) (plugin, slotID string) {
	ref = strings.TrimSpace(ref)
	i := strings.IndexByte(ref, '/')
	if i <= 0 || i >= len(ref)-1 {
		return "", ""
	}
	return strings.TrimSpace(ref[:i]), strings.TrimSpace(ref[i+1:])
}

// ListBots 按最近更新列出该用户的 Bot。
func (s *Store) ListBots(ctx context.Context, ownerUserID string) ([]Bot, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" {
		return nil, errors.New("owner_user_id is required")
	}
	rows, err := s.query(ctx, `SELECT `+botSelectCols+`
		FROM bots WHERE owner_user_id = $1 ORDER BY updated_at DESC, id DESC`, ownerUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Bot
	for rows.Next() {
		b, err := scanBot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// GetBot 读取属于该用户的一个 Bot。
func (s *Store) GetBot(ctx context.Context, ownerUserID, botID string) (Bot, error) {
	ownerUserID, botID = strings.TrimSpace(ownerUserID), strings.TrimSpace(botID)
	if ownerUserID == "" || botID == "" {
		return Bot{}, sql.ErrNoRows
	}
	return scanBot(s.queryRow(ctx, `SELECT `+botSelectCols+`
		FROM bots WHERE id = $1 AND owner_user_id = $2`, botID, ownerUserID))
}

// GetBotBySession 只认 bots.session_id；没有则 sql.ErrNoRows。
func (s *Store) GetBotBySession(ctx context.Context, ownerUserID, sessionID string) (Bot, error) {
	ownerUserID, sessionID = strings.TrimSpace(ownerUserID), strings.TrimSpace(sessionID)
	if ownerUserID == "" || sessionID == "" {
		return Bot{}, sql.ErrNoRows
	}
	return scanBot(s.queryRow(ctx, `SELECT `+botSelectCols+`
		FROM bots WHERE owner_user_id = $1 AND session_id = $2`, ownerUserID, sessionID))
}

// InsertBot 新建 Bot；id 空则生成 UUID。
func (s *Store) InsertBot(ctx context.Context, ownerUserID, title string) (Bot, error) {
	return s.InsertBotID(ctx, "", ownerUserID, title)
}

// InsertBotID 用指定 id 新建 Bot；id 空则生成 UUID。已有同 id 时返回现有行。
func (s *Store) InsertBotID(ctx context.Context, id, ownerUserID, title string) (Bot, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" {
		return Bot{}, errors.New("owner_user_id is required")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "助手"
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	b := Bot{ID: strings.TrimSpace(id), OwnerUserID: ownerUserID, Title: title, CreatedAt: now, UpdatedAt: now}
	if b.ID == "" {
		b.ID = uuid.NewString()
	}
	_, err := s.exec(ctx, `INSERT INTO bots (id, owner_user_id, title, session_id, created_at, updated_at) VALUES ($1, $2, $3, '', $4, $5)
		ON CONFLICT (id) DO NOTHING`, b.ID, b.OwnerUserID, b.Title, b.CreatedAt, b.UpdatedAt)
	if err != nil {
		return Bot{}, err
	}
	return s.GetBot(ctx, ownerUserID, b.ID)
}

// UpdateBotTitle 改标题。
func (s *Store) UpdateBotTitle(ctx context.Context, ownerUserID, botID, title string) (Bot, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "助手"
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := s.exec(ctx, `UPDATE bots SET title = $1, updated_at = $2 WHERE id = $3 AND owner_user_id = $4`,
		title, now, strings.TrimSpace(botID), strings.TrimSpace(ownerUserID))
	if err != nil {
		return Bot{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Bot{}, err
	}
	if n == 0 {
		return Bot{}, sql.ErrNoRows
	}
	return s.GetBot(ctx, ownerUserID, botID)
}

// UpdateBotAvatar 改头像；空串清掉头像。
func (s *Store) UpdateBotAvatar(ctx context.Context, ownerUserID, botID, avatarURL string) (Bot, error) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := s.exec(ctx, `UPDATE bots SET avatar_url = $1, updated_at = $2 WHERE id = $3 AND owner_user_id = $4`,
		strings.TrimSpace(avatarURL), now, strings.TrimSpace(botID), strings.TrimSpace(ownerUserID))
	if err != nil {
		return Bot{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Bot{}, err
	}
	if n == 0 {
		return Bot{}, sql.ErrNoRows
	}
	return s.GetBot(ctx, ownerUserID, botID)
}

// UpdateBotFastMode 开关快速模式（本尊追加协议）。
func (s *Store) UpdateBotFastMode(ctx context.Context, ownerUserID, botID string, fastMode bool) (Bot, error) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := s.exec(ctx, `UPDATE bots SET fast_mode = $1, updated_at = $2 WHERE id = $3 AND owner_user_id = $4`,
		fastMode, now, strings.TrimSpace(botID), strings.TrimSpace(ownerUserID))
	if err != nil {
		return Bot{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Bot{}, err
	}
	if n == 0 {
		return Bot{}, sql.ErrNoRows
	}
	return s.GetBot(ctx, ownerUserID, botID)
}

// SetBotChannelSlots 整槽写入助手绑定的 channel 插槽；同一插槽可被多个助手同时绑定（入站复制）。
func (s *Store) SetBotChannelSlots(ctx context.Context, ownerUserID, botID string, slots []string) (Bot, error) {
	ownerUserID, botID = strings.TrimSpace(ownerUserID), strings.TrimSpace(botID)
	if ownerUserID == "" || botID == "" {
		return Bot{}, errors.New("owner_user_id and bot_id are required")
	}
	encoded := EncodeChannelSlots(slots)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := s.exec(ctx, `UPDATE bots SET channel_slots = $1, updated_at = $2 WHERE id = $3 AND owner_user_id = $4`,
		encoded, now, botID, ownerUserID)
	if err != nil {
		return Bot{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Bot{}, err
	}
	if n == 0 {
		return Bot{}, sql.ErrNoRows
	}
	return s.GetBot(ctx, ownerUserID, botID)
}

// FindBotByChannelSlot 找绑定了该全局插槽的助手；没有则 sql.ErrNoRows。
func (s *Store) FindBotByChannelSlot(ctx context.Context, ownerUserID, slotRef string) (Bot, error) {
	ownerUserID, slotRef = strings.TrimSpace(ownerUserID), strings.TrimSpace(slotRef)
	if ownerUserID == "" || slotRef == "" {
		return Bot{}, sql.ErrNoRows
	}
	bots, err := s.ListBots(ctx, ownerUserID)
	if err != nil {
		return Bot{}, err
	}
	for _, b := range bots {
		for _, ref := range ParseChannelSlots(b.ChannelSlots) {
			if ref == slotRef {
				return b, nil
			}
		}
	}
	return Bot{}, sql.ErrNoRows
}

// SetBotWakeSlots 整槽写入助手绑定的唤醒插槽；同一插槽可被多个助手同时绑定（入站各自追加）。
func (s *Store) SetBotWakeSlots(ctx context.Context, ownerUserID, botID string, slots []string) (Bot, error) {
	ownerUserID, botID = strings.TrimSpace(ownerUserID), strings.TrimSpace(botID)
	if ownerUserID == "" || botID == "" {
		return Bot{}, errors.New("owner_user_id and bot_id are required")
	}
	encoded := EncodeWakeSlots(slots)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := s.exec(ctx, `UPDATE bots SET wake_slots = $1, updated_at = $2 WHERE id = $3 AND owner_user_id = $4`,
		encoded, now, botID, ownerUserID)
	if err != nil {
		return Bot{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Bot{}, err
	}
	if n == 0 {
		return Bot{}, sql.ErrNoRows
	}
	return s.GetBot(ctx, ownerUserID, botID)
}

// BindBotSession 把主会话写到 Bot；空 session_id 表示尚未绑定。
func (s *Store) BindBotSession(ctx context.Context, ownerUserID, botID, sessionID string) (Bot, error) {
	ownerUserID, botID, sessionID = strings.TrimSpace(ownerUserID), strings.TrimSpace(botID), strings.TrimSpace(sessionID)
	if ownerUserID == "" || botID == "" {
		return Bot{}, errors.New("owner_user_id and bot_id are required")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := s.exec(ctx, `UPDATE bots SET session_id = $1, updated_at = $2 WHERE id = $3 AND owner_user_id = $4`,
		sessionID, now, botID, ownerUserID)
	if err != nil {
		return Bot{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Bot{}, err
	}
	if n == 0 {
		return Bot{}, sql.ErrNoRows
	}
	if sessionID != "" {
		if err := s.SetSessionBotID(ctx, ownerUserID, sessionID, botID); err != nil {
			return Bot{}, err
		}
	}
	return s.GetBot(ctx, ownerUserID, botID)
}

// SessionBotID 读 sessions.bot_id；没有该会话则空串。
func (s *Store) SessionBotID(ctx context.Context, ownerUserID, sessionID string) (string, error) {
	ownerUserID, sessionID = strings.TrimSpace(ownerUserID), strings.TrimSpace(sessionID)
	if ownerUserID == "" || sessionID == "" {
		return "", nil
	}
	var botID string
	err := s.queryRow(ctx, `SELECT COALESCE(bot_id, '') FROM sessions WHERE id = $1 AND owner_user_id = $2`,
		sessionID, ownerUserID).Scan(&botID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return NormalizeSessionBotID(botID), err
}

// SetSessionBotID 给会话写 bot_id，不改 bots.session_id。
func (s *Store) SetSessionBotID(ctx context.Context, ownerUserID, sessionID, botID string) error {
	ownerUserID, sessionID, botID = strings.TrimSpace(ownerUserID), strings.TrimSpace(sessionID), strings.TrimSpace(botID)
	if ownerUserID == "" || sessionID == "" {
		return errors.New("owner_user_id and session_id are required")
	}
	_, err := s.exec(ctx, `UPDATE sessions SET bot_id = $1 WHERE id = $2 AND owner_user_id = $3`,
		botID, sessionID, ownerUserID)
	return err
}

// ListLiveSessionIDsByBot 未归档且 bot_id 为该 Bot 的会话。
func (s *Store) ListLiveSessionIDsByBot(ctx context.Context, ownerUserID, botID string) ([]string, error) {
	ownerUserID, botID = strings.TrimSpace(ownerUserID), strings.TrimSpace(botID)
	if ownerUserID == "" || botID == "" {
		return nil, errors.New("owner_user_id and bot_id are required")
	}
	rows, err := s.query(ctx, `SELECT id FROM sessions WHERE owner_user_id = $1 AND bot_id = $2 AND archived_at = ''`,
		ownerUserID, botID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

// LiveSessionID 未归档且属于该用户的会话；没有则 sql.ErrNoRows。
func (s *Store) LiveSessionID(ctx context.Context, ownerUserID, sessionID string) (string, error) {
	ownerUserID, sessionID = strings.TrimSpace(ownerUserID), strings.TrimSpace(sessionID)
	if ownerUserID == "" || sessionID == "" {
		return "", sql.ErrNoRows
	}
	var id string
	err := s.queryRow(ctx, `SELECT id FROM sessions WHERE id = $1 AND owner_user_id = $2 AND archived_at = ''`,
		sessionID, ownerUserID).Scan(&id)
	return strings.TrimSpace(id), err
}

// ListLiveSessionIDSet 一次判断这批会话里哪些还活着。
func (s *Store) ListLiveSessionIDSet(ctx context.Context, ownerUserID string, sessionIDs []string) (map[string]struct{}, error) {
	out := map[string]struct{}{}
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
	rows, err := s.query(ctx, `SELECT id FROM sessions WHERE owner_user_id = $1 AND archived_at = '' AND id IN (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if id = strings.TrimSpace(id); id != "" {
			out[id] = struct{}{}
		}
	}
	return out, rows.Err()
}

// DeleteBot 删除助手行，并归档它绑定的会话。
func (s *Store) DeleteBot(ctx context.Context, ownerUserID, botID string) (sessionID string, ok bool, err error) {
	ownerUserID, botID = strings.TrimSpace(ownerUserID), strings.TrimSpace(botID)
	if ownerUserID == "" || botID == "" {
		return "", false, errors.New("owner_user_id and bot_id are required")
	}
	b, err := s.GetBot(ctx, ownerUserID, botID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, err
	}
	ids := map[string]struct{}{}
	if sid := strings.TrimSpace(b.SessionID); sid != "" {
		ids[sid] = struct{}{}
	}
	live, err := s.ListLiveSessionIDsByBot(ctx, ownerUserID, botID)
	if err != nil {
		return "", false, err
	}
	for _, sid := range live {
		ids[sid] = struct{}{}
	}
	for sid := range ids {
		if _, err := s.ArchiveSession(ctx, ownerUserID, sid); err != nil {
			return "", false, err
		}
	}
	res, err := s.exec(ctx, `DELETE FROM bots WHERE id = $1 AND owner_user_id = $2`, botID, ownerUserID)
	if err != nil {
		return "", false, err
	}
	n, err := res.RowsAffected()
	return b.SessionID, n > 0, err
}

// SetBotStatus 写 running / paused。
func (s *Store) SetBotStatus(ctx context.Context, ownerUserID, botID, status string) (Bot, error) {
	status = strings.TrimSpace(status)
	if status != BotStatusRunning && status != BotStatusPaused {
		return Bot{}, errors.New("status must be running or paused")
	}
	now := nowRFC3339Nano()
	res, err := s.exec(ctx, `UPDATE bots SET status = $1, updated_at = $2 WHERE id = $3 AND owner_user_id = $4`,
		status, now, strings.TrimSpace(botID), strings.TrimSpace(ownerUserID))
	if err != nil {
		return Bot{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Bot{}, err
	}
	if n == 0 {
		return Bot{}, sql.ErrNoRows
	}
	return s.GetBot(ctx, ownerUserID, botID)
}

// SetBotWake 整槽写入下次醒来（时间 + 编码后的块表）；nextWakeAt / wakeText 皆空即清空。
func (s *Store) SetBotWake(ctx context.Context, ownerUserID, botID, nextWakeAt, wakeText string) (Bot, error) {
	now := nowRFC3339Nano()
	res, err := s.exec(ctx, `UPDATE bots SET next_wake_at = $1, wake_text = $2, updated_at = $3 WHERE id = $4 AND owner_user_id = $5`,
		strings.TrimSpace(nextWakeAt), strings.TrimSpace(wakeText), now, strings.TrimSpace(botID), strings.TrimSpace(ownerUserID))
	if err != nil {
		return Bot{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Bot{}, err
	}
	if n == 0 {
		return Bot{}, sql.ErrNoRows
	}
	return s.GetBot(ctx, ownerUserID, botID)
}

// SetBotWakeAt 只改工作闹钟时间，不碰唤醒词块。
func (s *Store) SetBotWakeAt(ctx context.Context, ownerUserID, botID, nextWakeAt string) (Bot, error) {
	ownerUserID, botID = strings.TrimSpace(ownerUserID), strings.TrimSpace(botID)
	nextWakeAt = strings.TrimSpace(nextWakeAt)
	now := nowRFC3339Nano()
	res, err := s.exec(ctx, `UPDATE bots SET next_wake_at = $1, updated_at = $2 WHERE id = $3 AND owner_user_id = $4`,
		nextWakeAt, now, botID, ownerUserID)
	if err != nil {
		return Bot{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Bot{}, err
	}
	if n == 0 {
		return Bot{}, sql.ErrNoRows
	}
	return s.GetBot(ctx, ownerUserID, botID)
}

// ClearBotWake 清空闹钟与全部唤醒词块。
func (s *Store) ClearBotWake(ctx context.Context, ownerUserID, botID string) (Bot, error) {
	return s.SetBotWake(ctx, ownerUserID, botID, "", "")
}

// ReplaceBotWakeBlock 模型设定：覆盖本块正文；其它设定块不动。
// until 非空时覆盖模型侧闹钟；若插件设定块已把 next_wake_at 拨得更早，与之取更早。
func (s *Store) ReplaceBotWakeBlock(ctx context.Context, ownerUserID, botID, key, text, until string) (Bot, error) {
	return s.writeBotWakeBlock(ctx, ownerUserID, botID, key, text, until, false)
}

// AppendBotWakeBlock 插件设定：本块按行追加去重；until 非空时与现有闹钟取更早。
func (s *Store) AppendBotWakeBlock(ctx context.Context, ownerUserID, botID, key, text, until string) (Bot, error) {
	return s.writeBotWakeBlock(ctx, ownerUserID, botID, key, text, until, true)
}

func (s *Store) writeBotWakeBlock(ctx context.Context, ownerUserID, botID, key, text, until string, appendMode bool) (Bot, error) {
	ownerUserID, botID = strings.TrimSpace(ownerUserID), strings.TrimSpace(botID)
	key = strings.TrimSpace(key)
	text = strings.TrimSpace(text)
	until = strings.TrimSpace(until)
	if key == "" {
		return Bot{}, errors.New("wake block key is required")
	}
	b, err := s.GetBot(ctx, ownerUserID, botID)
	if err != nil {
		return Bot{}, err
	}
	blocks := ParseWakeBlocks(b.WakeText)
	if appendMode {
		if text != "" {
			blocks[key] = MergeWakeFocus(blocks[key], text)
		}
	} else {
		if text == "" {
			delete(blocks, key)
		} else {
			blocks[key] = text
		}
	}
	next := b.NextWakeAt
	if until != "" {
		if appendMode {
			// 插件设定：只把自己的尽快醒意向并进共享闹钟。
			if strings.TrimSpace(next) == "" {
				next = until
			} else {
				next = earlierRFC3339(next, until)
			}
		} else {
			// 模型设定：覆盖自己的闹钟；仍有插件/任务块且共享闹钟为空或已到期时，与现在取更早（急件收工后马上再醒）。
			// 共享闹钟还在未来（例如已排好时间的 session 块）时不动它，只与模型闹钟取更早。
			next = until
			if wakeHasOtherBlocks(blocks, key) {
				if strings.TrimSpace(b.NextWakeAt) == "" || WakeAtDue(b.NextWakeAt, time.Now().UTC()) {
					next = earlierRFC3339(next, nowRFC3339Nano())
				}
				if strings.TrimSpace(b.NextWakeAt) != "" {
					next = earlierRFC3339(next, b.NextWakeAt)
				}
			}
		}
		next = FoldCronWakeAt(next, b.WakeCron, time.Now().UTC())
	}
	return s.SetBotWake(ctx, ownerUserID, botID, next, EncodeWakeBlocks(blocks))
}

// wakeHasOtherBlocks 是否还有本 key 以外的设定块。
func wakeHasOtherBlocks(blocks map[string]string, key string) bool {
	for k, v := range blocks {
		if strings.TrimSpace(k) == "" || strings.TrimSpace(v) == "" || k == key {
			continue
		}
		return true
	}
	return false
}

// CancelAssistantWake 取消模型闹钟意图：清时间与 assistant 块；其它块保留并在仍有块时补 defaultUntil。
func (s *Store) CancelAssistantWake(ctx context.Context, ownerUserID, botID string, defaultUntil string) (Bot, error) {
	ownerUserID, botID = strings.TrimSpace(ownerUserID), strings.TrimSpace(botID)
	defaultUntil = strings.TrimSpace(defaultUntil)
	b, err := s.GetBot(ctx, ownerUserID, botID)
	if err != nil {
		return Bot{}, err
	}
	blocks := ParseWakeBlocks(b.WakeText)
	delete(blocks, WakeBlockAssistant)
	now := time.Now().UTC()
	next := ""
	if len(blocks) > 0 {
		next = defaultUntil
		if next == "" {
			next = now.Add(6 * time.Hour).Format(time.RFC3339Nano)
		}
	}
	next = FoldCronWakeAt(next, b.WakeCron, now)
	return s.SetBotWake(ctx, ownerUserID, botID, next, EncodeWakeBlocks(blocks))
}

// SetBotWakeCron 整槽写入 wake_cron，并重拨 next_wake_at：
// 仍有一次焦点块时保留现有闹钟与 cron 取更早；无一次块时只按 cron（可拨空）。
func (s *Store) SetBotWakeCron(ctx context.Context, ownerUserID, botID, wakeCron string) (Bot, error) {
	ownerUserID, botID = strings.TrimSpace(ownerUserID), strings.TrimSpace(botID)
	wakeCron = strings.TrimSpace(wakeCron)
	b, err := s.GetBot(ctx, ownerUserID, botID)
	if err != nil {
		return Bot{}, err
	}
	stamp := nowRFC3339Nano()
	res, err := s.exec(ctx, `UPDATE bots SET wake_cron = $1, updated_at = $2 WHERE id = $3 AND owner_user_id = $4`,
		wakeCron, stamp, botID, ownerUserID)
	if err != nil {
		return Bot{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Bot{}, err
	}
	if n == 0 {
		return Bot{}, sql.ErrNoRows
	}
	candidate := ""
	if strings.TrimSpace(BotWakeFocus(b.WakeText)) != "" {
		candidate = b.NextWakeAt
	}
	next := FoldCronWakeAt(candidate, wakeCron, time.Now().UTC())
	if next != b.NextWakeAt {
		return s.SetBotWakeAt(ctx, ownerUserID, botID, next)
	}
	return s.GetBot(ctx, ownerUserID, botID)
}

// UpsertBotWakeCron 按 id 覆盖或删除一条 cron，并重拨闹钟。
func (s *Store) UpsertBotWakeCron(ctx context.Context, ownerUserID, botID string, entry WakeCronEntry) (Bot, error) {
	b, err := s.GetBot(ctx, ownerUserID, botID)
	if err != nil {
		return Bot{}, err
	}
	entry = normalizeWakeCronEntry(entry)
	if entry.Expr != "" {
		if err := ValidateWakeCronEntry(entry); err != nil {
			return Bot{}, err
		}
	}
	encoded := UpsertWakeCron(b.WakeCron, entry)
	return s.SetBotWakeCron(ctx, ownerUserID, botID, encoded)
}

// ClearBotWakeCron 清空全部 cron 并重拨（仅保留一次块对应的闹钟语义由 Fold 处理）。
func (s *Store) ClearBotWakeCron(ctx context.Context, ownerUserID, botID string) (Bot, error) {
	return s.SetBotWakeCron(ctx, ownerUserID, botID, ClearWakeCron())
}

// ArmBotWakeFromCron 在 next_wake_at 为空时按 cron 拨闹钟；已有闹钟则与 cron 取更早。
func (s *Store) ArmBotWakeFromCron(ctx context.Context, ownerUserID, botID string) (Bot, error) {
	b, err := s.GetBot(ctx, ownerUserID, botID)
	if err != nil {
		return Bot{}, err
	}
	next := FoldCronWakeAt(b.NextWakeAt, b.WakeCron, time.Now().UTC())
	if next == b.NextWakeAt {
		return b, nil
	}
	return s.SetBotWakeAt(ctx, ownerUserID, botID, next)
}

// ParseWakeBlocks 读 wake_text：JSON 块表；旧纯文本视为 assistant 一块。
func ParseWakeBlocks(raw string) map[string]string {
	raw = strings.TrimSpace(raw)
	out := map[string]string{}
	if raw == "" {
		return out
	}
	if raw[0] == '{' {
		var decoded map[string]string
		if err := json.Unmarshal([]byte(raw), &decoded); err == nil {
			for k, v := range decoded {
				k, v = strings.TrimSpace(k), strings.TrimSpace(v)
				if k == "" || v == "" {
					continue
				}
				out[k] = v
			}
			return out
		}
	}
	out[WakeBlockAssistant] = raw
	return out
}

// EncodeWakeBlocks 编码块表；空表为 ""。
func EncodeWakeBlocks(blocks map[string]string) string {
	clean := map[string]string{}
	for k, v := range blocks {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "" || v == "" {
			continue
		}
		clean[k] = v
	}
	if len(clean) == 0 {
		return ""
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return ""
	}
	return string(raw)
}

// DueWakeParts 拆用户开口要带走的到期块。
// 非 assistant 块到期；assistant 块仅在工作钟已到时到期。
func DueWakeParts(raw string, workDue bool) (due, kept map[string]string) {
	due = map[string]string{}
	kept = map[string]string{}
	for k, v := range ParseWakeBlocks(raw) {
		if k == WakeBlockAssistant && !workDue {
			kept[k] = v
			continue
		}
		due[k] = v
	}
	return due, kept
}

// RenderWakeBlocks 拼接展示 / 入队焦点：assistant 优先，其余按 key 排序。
func RenderWakeBlocks(blocks map[string]string) string {
	if len(blocks) == 0 {
		return ""
	}
	var parts []string
	if a := strings.TrimSpace(blocks[WakeBlockAssistant]); a != "" {
		parts = append(parts, a)
	}
	keys := make([]string, 0, len(blocks))
	for k := range blocks {
		if k == WakeBlockAssistant {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if v := strings.TrimSpace(blocks[k]); v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, "\n")
}

// BotWakeFocus 从原始 wake_text 拼出焦点正文。
func BotWakeFocus(raw string) string {
	return RenderWakeBlocks(ParseWakeBlocks(raw))
}

// MergeWakeFocus 按非空行追加去重，保序。
func MergeWakeFocus(existing, add string) string {
	var out []string
	seen := map[string]bool{}
	addLine := func(line string) {
		line = strings.TrimSpace(line)
		if line == "" || seen[line] {
			return
		}
		seen[line] = true
		out = append(out, line)
	}
	for _, line := range strings.Split(existing, "\n") {
		addLine(line)
	}
	for _, line := range strings.Split(add, "\n") {
		addLine(line)
	}
	return strings.Join(out, "\n")
}

func earlierRFC3339(a, b string) string {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	ta, ea := time.Parse(time.RFC3339Nano, a)
	if ea != nil {
		ta, ea = time.Parse(time.RFC3339, a)
	}
	tb, eb := time.Parse(time.RFC3339Nano, b)
	if eb != nil {
		tb, eb = time.Parse(time.RFC3339, b)
	}
	if ea != nil {
		return b
	}
	if eb != nil {
		return a
	}
	if tb.Before(ta) {
		return b
	}
	return a
}

// WakeAtDue 判断 RFC3339 / RFC3339Nano 闹钟是否已到期。
func WakeAtDue(raw string, now time.Time) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t, err = time.Parse(time.RFC3339, raw)
	}
	if err != nil {
		return false
	}
	return !t.After(now.UTC())
}

// ListDueBots 列出 running 且工作钟已到期的助手；不清空闹钟（投递成功后再清）。
func (s *Store) ListDueBots(ctx context.Context, now string) ([]Bot, error) {
	now = strings.TrimSpace(now)
	if now == "" {
		now = nowRFC3339Nano()
	}
	rows, err := s.query(ctx, `SELECT `+botSelectCols+`
		FROM bots
		WHERE status = $1 AND next_wake_at <> '' AND next_wake_at <= $2
		ORDER BY next_wake_at ASC`,
		BotStatusRunning, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Bot{}
	for rows.Next() {
		b, err := scanBot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
