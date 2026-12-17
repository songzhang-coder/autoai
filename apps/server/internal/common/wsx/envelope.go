package wsx

import (
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// ProtocolVersion 当前下行信封版本（硬切，无双发）。
const ProtocolVersion = 4

// Envelope 是浏览器 WebSocket 使用的 v4 事件信封。
type Envelope struct {
	ProtocolVersion int       `json:"protocolVersion"`
	EventID         string    `json:"eventId"`
	SessionID       string    `json:"sessionId"`
	TurnID          string    `json:"turnId"`
	RunID           string    `json:"runId"`
	Seq             int       `json:"seq"`
	Timestamp       time.Time `json:"ts"`
	OwnerUserID     string    `json:"ownerUserId,omitempty"`
	AgentName       string    `json:"agent_name,omitempty"`
	Kind            string    `json:"kind"`
	Type            string    `json:"type"`
	Data            any       `json:"data"`
	Artifacts       any       `json:"artifacts,omitempty"`
}

// NewSnapshot 创建浏览器首连和状态快照使用的 v4 信封。
func NewSnapshot(sessionID string, ownerUserID string, eventType string, data any) Envelope {
	return Envelope{
		ProtocolVersion: ProtocolVersion,
		EventID:         uuid.NewString(),
		SessionID:       sessionID,
		TurnID:          "init",
		RunID:           "main",
		Seq:             0,
		Timestamp:       time.Now().UTC(),
		OwnerUserID:     ownerUserID,
		Kind:            "snapshot",
		Type:            eventType,
		Data:            data,
	}
}

// NewRunnerEvent 创建 runner 输出对应的浏览器 v4 事件信封。
func NewRunnerEvent(sessionID string, ownerUserID string, eventType string, data any) Envelope {
	return Envelope{
		ProtocolVersion: ProtocolVersion,
		EventID:         uuid.NewString(),
		SessionID:       sessionID,
		TurnID:          uuid.NewString(),
		RunID:           "main",
		Seq:             0,
		Timestamp:       time.Now().UTC(),
		OwnerUserID:     ownerUserID,
		Kind:            "delta",
		Type:            eventType,
		Data:            data,
	}
}

// WriteJSON 将业务对象序列化到 WebSocket，调用方负责连接生命周期。
func WriteJSON(conn *websocket.Conn, payload any) error {
	return conn.WriteJSON(payload)
}
