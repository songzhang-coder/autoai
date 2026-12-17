package channel

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/store"
)

const (
	ingressSourceResume = "resume"
	resumeBeat          = "resume"
	maxResumeAttempts   = 3
	shutdownResumeHint  = "服务即将重启，任务将自动继续"
)

// resumeRunningSessions 网关启动：扫 DB 里仍 running 的会话并续跑。
func (m *Manager) resumeRunningSessions(ctx context.Context) {
	if m == nil || m.store == nil {
		return
	}
	rows, err := m.store.ListRunningSessions(ctx)
	if err != nil {
		slog.Warn("list running sessions", "err", err)
		return
	}
	for _, rec := range rows {
		m.resumeSession(ctx, rec)
	}
}

func (m *Manager) resumeSession(ctx context.Context, rec store.SessionOwner) {
	sessionID := NormalizeSessionID(rec.SessionID)
	userID := strings.TrimSpace(rec.OwnerUserID)
	if sessionID == "" || userID == "" {
		return
	}
	hasTurn, err := m.store.SessionHasTurn(ctx, sessionID)
	if err != nil {
		slog.Warn("resume session history", "sessionId", sessionID, "err", err)
		return
	}
	if !hasTurn {
		slog.Info("skip resume empty session", "sessionId", sessionID)
		m.markSessionIdle(sessionID, "")
		return
	}
	if _, err := m.startResumeTurn(ctx, sessionID, userID); err != nil {
		slog.Warn("resume interrupted session", "sessionId", sessionID, "err", err)
	}
}

func (m *Manager) startResumeTurn(ctx context.Context, sessionID, userID string) (string, error) {
	return m.startResumeTurnFrom(ctx, sessionID, userID, m.currentUserStopGen(sessionID))
}

func (m *Manager) startResumeTurnFrom(ctx context.Context, sessionID, userID string, fromGen int) (string, error) {
	sessionID = NormalizeSessionID(sessionID)
	userID = strings.TrimSpace(userID)
	if sessionID == "" || userID == "" {
		return "", errors.New("session id is required")
	}
	if m.stoppedSince(sessionID, fromGen) {
		slog.Info("skip resume after user stop", "sessionId", sessionID)
		return "", nil
	}
	// 空正文：模型对着历史直接续跑；Beat=resume 只给时间线「恢复」短签。
	// 本尊常驻走 EnqueuePrompt → BotServe，与 wake/dream 同一条 stamp beat 链。
	return m.EnqueuePrompt(ctx, app.PromptEnqueueRequest{
		UserID:      userID,
		SessionID:   sessionID,
		ChannelType: ingressSourceResume,
		Beat:        resumeBeat,
	})
}

func (m *Manager) markSessionRunning(sessionID, userID string) {
	if m == nil || m.store == nil {
		return
	}
	if err := m.store.MarkSessionTurnRunning(context.Background(), sessionID, userID); err != nil {
		slog.Warn("mark session running", "sessionId", sessionID, "err", err)
	}
}

// markSessionIdle 会话转 idle；runID 非空时仅结束匹配的语音交接。
func (m *Manager) markSessionIdle(sessionID string, runID string) {
	if m == nil {
		return
	}
	if m.voiceHub != nil {
		m.voiceHub.EndHandoff(sessionID, runID)
	}
	if m.store == nil {
		return
	}
	if err := m.store.MarkSessionTurnIdle(context.Background(), sessionID); err != nil {
		slog.Warn("mark session idle", "sessionId", sessionID, "err", err)
	}
}

func (m *Manager) clearResumeAttempts(sessionID string) {
	sessionID = NormalizeSessionID(sessionID)
	if m == nil || sessionID == "" {
		return
	}
	m.mu.Lock()
	delete(m.resumeAttempts, sessionID)
	m.mu.Unlock()
}

func (m *Manager) bumpUserStop(sessionID string) {
	sessionID = NormalizeSessionID(sessionID)
	if m == nil || sessionID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.userStopGen == nil {
		m.userStopGen = map[string]int{}
	}
	m.userStopGen[sessionID]++
}

func (m *Manager) currentUserStopGen(sessionID string) int {
	sessionID = NormalizeSessionID(sessionID)
	if m == nil || sessionID == "" {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.userStopGen == nil {
		return 0
	}
	return m.userStopGen[sessionID]
}

func (m *Manager) stoppedSince(sessionID string, startGen int) bool {
	return m.currentUserStopGen(sessionID) != startGen
}

func (m *Manager) takeResumeAttempt(sessionID string) (int, bool) {
	sessionID = NormalizeSessionID(sessionID)
	if m == nil || sessionID == "" {
		return 0, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.resumeAttempts == nil {
		m.resumeAttempts = map[string]int{}
	}
	n := m.resumeAttempts[sessionID] + 1
	if n > maxResumeAttempts {
		return n, false
	}
	m.resumeAttempts[sessionID] = n
	return n, true
}

// prepareRecoverableResume 可恢复错误在预算内准备续跑；调用方先放开 prompt 门闩再 spawnResumeTurn。
func (m *Manager) prepareRecoverableResume(sessionID string, err error) (time.Duration, bool) {
	if m == nil || m.shuttingDown.Load() {
		return 0, false
	}
	kind, ok := recoverableResumeKind(err)
	if !ok {
		return 0, false
	}
	n := 0
	ok = false
	if kind == "unavailable" {
		n = m.nextResumeAttempt(sessionID)
		ok = true
	} else {
		n, ok = m.takeResumeAttempt(sessionID)
	}
	if !ok {
		return 0, false
	}
	delay := time.Duration(0)
	if kind == "rate_limited" || kind == "unavailable" {
		delay = resumeBackoff(n)
	}
	slog.Info("resume after recoverable error", "sessionId", sessionID, "kind", kind, "attempt", n)
	return delay, true
}

func (m *Manager) spawnResumeTurn(sessionID, userID string, delay time.Duration) {
	startGen := m.currentUserStopGen(sessionID)
	go func() {
		if delay > 0 {
			time.Sleep(delay)
		}
		if m.shuttingDown.Load() {
			return
		}
		if _, err := m.startResumeTurnFrom(context.Background(), sessionID, userID, startGen); err != nil {
			slog.Warn("resume enqueue", "sessionId", sessionID, "err", err)
		}
	}()
}

func recoverableResumeKind(err error) (string, bool) {
	if err == nil || isUserPromptCancel(err) {
		return "", false
	}
	if errors.Is(err, llm.ErrPromptTooLong) {
		return "", false
	}
	// Cursor API Key / 鉴权失败重试只会把 UI 卡在「加载上下文」。
	if isPermanentAuthError(err) {
		return "", false
	}
	if errors.Is(err, llm.ErrRateLimited) {
		return "rate_limited", true
	}
	if isUnavailableError(err) {
		return "unavailable", true
	}
	if errors.Is(err, llm.ErrEmptyOutput) {
		return "empty_output", true
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout", true
	}
	// 上游 Realtime 明确不可用（无 replica / unhealthy）续跑只会刷屏。
	if isPermanentUpstreamError(err) {
		return "", false
	}
	// 只续跑上面列明的种类；协议/粘连/断线由调用方重建连接，空转 resume 只会叠错。
	return "", false
}

func isPermanentUpstreamError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"no live replica",
		"failed_precondition",
		"上游 realtime 服务异常",
		"上游 realtime 未就绪",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func isPermanentAuthError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "invalid user api key") {
		return true
	}
	if strings.Contains(msg, "api key exchange failed (401)") {
		return true
	}
	if strings.Contains(msg, "unauthorized") && strings.Contains(msg, "api key") {
		return true
	}
	return false
}

func (m *Manager) nextResumeAttempt(sessionID string) int {
	sessionID = NormalizeSessionID(sessionID)
	if m == nil || sessionID == "" {
		return 1
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.resumeAttempts == nil {
		m.resumeAttempts = map[string]int{}
	}
	n := m.resumeAttempts[sessionID] + 1
	m.resumeAttempts[sessionID] = n
	return n
}

func resumeBackoff(attempt int) time.Duration {
	switch attempt {
	case 1:
		return 5 * time.Second
	case 2:
		return 15 * time.Second
	default:
		return 45 * time.Second
	}
}
