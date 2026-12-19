package channel

import "math"

// ensureACPUsageStateLocked 返回会话用量状态（调用方必须已持锁）。
func (m *Manager) ensureACPUsageStateLocked(sessionID string) *acpSessionUsageState {
	if m.acpSessionUsage == nil {
		m.acpSessionUsage = make(map[string]*acpSessionUsageState)
	}
	st := m.acpSessionUsage[sessionID]
	if st == nil {
		st = &acpSessionUsageState{}
		m.acpSessionUsage[sessionID] = st
	}
	return st
}

// acpContextUsed 返回当前上下文占用（估算或 usage_update 实测）。
func (m *Manager) acpContextUsed(sessionID string) int {
	if m == nil {
		return 0
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.acpSessionUsage[sessionID]
	if st == nil {
		return 0
	}
	return st.contextUsedTokens
}

// resetACPContextUsage 压缩后占用归零，累计流入量保留，后续按增量涨。
func (m *Manager) resetACPContextUsage(sessionID string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.ensureACPUsageStateLocked(sessionID)
	st.settledTokens = st.inputTokens + st.outputTokens
	st.contextUsedTokens = 0
}

// acpContextUsagePayload 返回上下文占用：有 usage_update 时用实测，否则用增量估算；上限为本尊压缩门闩。
func (m *Manager) acpContextUsagePayload(sessionID string) map[string]any {
	if m == nil {
		return nil
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.acpSessionUsage[sessionID]
	if st == nil {
		return nil
	}
	return acpContextUsageFromState(st)
}

// applyACPUsageUpdate 消化标准 ACP usage_update（used/size）；Cursor 上报真实占用时覆盖估算值。
func (m *Manager) applyACPUsageUpdate(sessionID string, update map[string]any) map[string]any {
	if m == nil || update == nil {
		return nil
	}
	sessionID = NormalizeSessionID(sessionID)
	used := numberValue(update["used"], -1)
	size := numberValue(update["size"], -1)
	if sessionID == "" || used < 0 || size <= 0 {
		return nil
	}
	percentage := math.Round((float64(used)/float64(size))*1000) / 10
	if percentage < 0 {
		percentage = 0
	}
	m.mu.Lock()
	st := m.ensureACPUsageStateLocked(sessionID)
	st.contextUsedTokens = used
	m.mu.Unlock()
	return map[string]any{
		"totalTokens":  used,
		"rawMaxTokens": size,
		"percentage":   percentage,
		"categories":   acpConversationCategories(used),
	}
}
