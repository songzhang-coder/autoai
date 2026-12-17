package channel

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"autoai/agent/internal/common/textutil"
	"autoai/agent/internal/common/wsx"
)

// persistSessionEnvelope 将标准 envelope 写入 Go DB。
// item.delta 等直播帧不走此路径（liveOnlyEnvelope）；item.completed 按 index 合并。
func (m *Manager) persistSessionEnvelope(ctx context.Context, envelope wsx.Envelope) error {
	if m == nil || m.store == nil {
		return errors.New("session event store is not initialized")
	}
	if envelope.SessionID == "" {
		return errors.New("session event requires session id")
	}
	if envelope.EventID == "" {
		return errors.New("session event requires event id")
	}
	if envelope.Type == "" {
		return errors.New("session event requires type")
	}
	if envelope.Timestamp.IsZero() {
		return errors.New("session event requires timestamp")
	}
	stored := envelope
	stored.Data = textutil.SanitizeJSONValue(envelope.Data)
	if envelope.Artifacts != nil {
		stored.Artifacts = textutil.SanitizeJSONValue(envelope.Artifacts)
	}
	body, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	step := time.Now()
	if err := m.store.PersistSessionEvent(ctx, envelope, string(body)); err != nil {
		notePushSlow("session_event", time.Since(step), envelope, "err", err.Error())
		return err
	}
	notePushSlow("session_event", time.Since(step), envelope)
	// 助手 IM 独立表：写入时物化，展示只查 bot_im_messages。
	step = time.Now()
	if err := m.store.MaterializeBotImFromEnvelope(ctx, envelope); err != nil {
		notePushSlow("bot_im", time.Since(step), envelope, "err", err.Error())
		return err
	}
	notePushSlow("bot_im", time.Since(step), envelope)
	return nil
}
