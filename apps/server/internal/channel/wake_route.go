package channel

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// pluginTurn 插件这一帧要开的会话。worker 为真时 sessionID 是长任务，正文直接入队，不进本尊醒来词。
type pluginTurn struct {
	sessionID string
	worker    bool
	beat      string
}

// wakeRouteFromPayload 插件唤醒参数：wakeTarget=bot|worker，worker 时带 workerId，beat 可选（做梦插件写 dream）。
func wakeRouteFromPayload(payload []byte) (target, workerID, beat string) {
	var obj map[string]any
	if err := json.Unmarshal(payload, &obj); err != nil {
		return "", "", ""
	}
	return strings.TrimSpace(stringValue(obj["wakeTarget"], "")),
		strings.TrimSpace(stringValue(obj["workerId"], "")),
		strings.TrimSpace(stringValue(obj["beat"], ""))
}

// pluginTurnTarget 解析插件帧。routed 为假（普通开口）时原样返回本会话。
// wakeTarget=worker 时先保证长任务存在，再把这一轮改投到 workerId。
func (m *Manager) pluginTurnTarget(ctx context.Context, user, sessionID string, payload []byte, routed bool) (pluginTurn, error) {
	sessionID = strings.TrimSpace(sessionID)
	if !routed {
		return pluginTurn{sessionID: sessionID}, nil
	}
	target, workerID, beat := wakeRouteFromPayload(payload)
	switch target {
	case "", "bot":
		return pluginTurn{sessionID: sessionID, beat: beat}, nil
	case "worker":
		if workerID == "" {
			return pluginTurn{}, errors.New("workerId is required")
		}
		if m == nil || m.life == nil {
			return pluginTurn{}, errors.New("long task unavailable")
		}
		if _, err := m.life.OpenWorker(ctx, user, sessionID, workerID); err != nil {
			return pluginTurn{}, err
		}
		if beat == "" {
			beat = "wake"
		}
		return pluginTurn{sessionID: workerID, worker: true, beat: beat}, nil
	default:
		return pluginTurn{}, errors.New("wakeTarget must be bot or worker")
	}
}
