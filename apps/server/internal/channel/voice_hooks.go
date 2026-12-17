package channel

import (
	"context"
	"strings"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/wsx"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/voice"
)

const voiceHandoffBeat = "voice_handoff"

// 编译期确认 Manager 实现语音桥回调。
var _ voice.SessionHooks = (*Manager)(nil)

// VoiceHub 返回会话语音媒体面（供网关 /ws/voice）。
func (m *Manager) VoiceHub() *voice.Hub {
	if m == nil {
		return nil
	}
	return m.voiceHub
}

// SessionOwner 实现 voice.SessionHooks。
func (m *Manager) SessionOwner(sessionID string) (userID string, ok bool) {
	sess, ok := m.sessionInfo(sessionID)
	if !ok {
		return "", false
	}
	return strings.TrimSpace(sess.UserID), strings.TrimSpace(sess.UserID) != ""
}

// VoiceEnv 实现 voice.SessionHooks：会话覆盖环境（含 LLM_API_KEY），
// 会话没有选择模型服务商时补上网关默认模型（LLM_*）。
func (m *Manager) VoiceEnv(ctx context.Context, userID, sessionID string) (map[string]string, error) {
	env, err := m.store.GetSessionOverrideEnv(ctx, userID, sessionID)
	if err != nil {
		return nil, err
	}
	return withDefaultModel(env, m.config.DefaultModel), nil
}

// VoiceInstructions 实现 voice.SessionHooks：拼 Omni 快聊人设（基线/岗位/记忆）。
func (m *Manager) VoiceInstructions(ctx context.Context, userID, sessionID string) string {
	if m == nil {
		return voice.BuildVoiceInstructions("", "", "")
	}
	env, err := m.store.GetSessionOverrideEnv(ctx, userID, sessionID)
	if err != nil || env == nil {
		env = map[string]string{}
	}
	baseline := kernel.PromptSection(env, kernel.KeyPromptBaseline)
	duty := kernel.PromptSection(env, kernel.KeyPromptSessionRules)
	memory := m.pushAccountMemory(ctx, userID, sessionID)
	return voice.BuildVoiceInstructions(baseline, duty, memory)
}

// PushVoiceEvent 实现 voice.SessionHooks：推 v4 控制事件。
func (m *Manager) PushVoiceEvent(sessionID, userID, typ string, data map[string]any) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	if data == nil {
		data = map[string]any{}
	}
	_ = m.pushEnvelope(sessionID, wsx.NewRunnerEvent(sessionID, userID, typ, data))
}

// IngestHandoff 实现 voice.SessionHooks：以 voice_handoff Beat 开独立回合（忙则等闲，不 Steer）。
func (m *Manager) IngestHandoff(ctx context.Context, sessionID, text string) (string, error) {
	text = strings.TrimSpace(text)
	sessionID = strings.TrimSpace(sessionID)
	if text == "" || sessionID == "" {
		return "", nil
	}
	userID, ok := m.SessionOwner(sessionID)
	if !ok || userID == "" {
		return "", errHandoffSession("session not attached")
	}
	return m.startPromptWhenIdle(ctx, PromptItem{
		UserID:      userID,
		SessionID:   sessionID,
		ChannelType: app.ChannelWeb,
		Text:        text,
		Beat:        voiceHandoffBeat,
	})
}

type handoffSessionError struct{ msg string }

func (e handoffSessionError) Error() string { return e.msg }

func errHandoffSession(msg string) error { return handoffSessionError{msg: msg} }

// activePromptRunID 当前占用门闩的 prompt run（Reply→口述绑 run）。
func (m *Manager) activePromptRunID(sessionID string) string {
	sessionID = NormalizeSessionID(sessionID)
	if m == nil || sessionID == "" {
		return ""
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return strings.TrimSpace(m.activePromptJobs[sessionID])
}

// withDefaultModel 与普通回合一致：会话级存储没写 LLM_PROVIDER 时，使用网关的默认模型
// （LLM_PROVIDER / LLM_BASE_URL / LLM_MODEL / LLM_API_KEY）。返回新 map，不改传入的 env。
func withDefaultModel(env map[string]string, d config.Model) map[string]string {
	if strings.TrimSpace(env[kernel.KeyModelProtocol]) != "" || strings.TrimSpace(d.Protocol) == "" {
		return env
	}
	out := make(map[string]string, len(env)+4)
	for k, v := range env {
		out[k] = v
	}
	out[kernel.KeyModelProtocol] = strings.TrimSpace(d.Protocol)
	out[kernel.KeyModelBaseURL] = strings.TrimSpace(d.BaseURL)
	out[kernel.KeyModel] = strings.TrimSpace(d.Model)
	key := strings.TrimSpace(d.APIKey)
	if key == "" {
		key = strings.TrimSpace(d.AuthToken)
	}
	out[kernel.KeyModelAPIKey] = key
	return out
}
