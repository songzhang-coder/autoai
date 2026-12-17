package session

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"autoai/agent/internal/access"
	"autoai/agent/internal/agentloop"
	"autoai/agent/internal/common/httpx"
	"autoai/agent/internal/common/sessionenv"
	commonstore "autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
)

// handleContext GET /api/sessions/context?sessionId=：
// 返回 Context Usage 分项、System 分段正文（点击展开）与 Messages 摘要。
// 占用优先读 sessions.context_usage；若只有 Conversation 单桶（ACP），按当前宿主 System 补全分项。
func (m *Module) handleContext(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet) {
		return
	}
	started := time.Now()
	scope, ok := access.RequireSession(m.ctx, w, r, r.URL.Query().Get("sessionId"), access.Web)
	if !ok {
		return
	}
	loadStarted := time.Now()
	usage, err := m.ctx.Store.GetSessionContextUsage(r.Context(), scope.SessionID)
	loadMs := time.Since(loadStarted)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	policy := m.compactPolicy(r.Context(), scope.UserID, scope.SessionID)
	modelWindow := m.sessionContextWindow(r.Context(), scope.UserID, scope.SessionID)
	rawMax := kernel.CompactRawMaxTokens(policy, modelWindow)

	history := commonstore.NewSessionHistory(m.ctx.Store)
	view, viewErr := history.LoadModelContextView(r.Context(), scope.UserID, scope.SessionID)
	messages := view.Messages
	if messages == nil {
		messages = []map[string]any{}
	}
	messageCount := view.MessageCount
	if messageCount <= 0 {
		messageCount = len(messages)
	}

	inspectStarted := time.Now()
	sections, sectionErr := m.inspectSystemSections(r, scope)
	inspectMs := time.Since(inspectStarted)

	resp := map[string]any{
		"sessionId":       scope.SessionID,
		"sections":        sections,
		"messageCount":    messageCount,
		"messagesSummary": summarizeContextMessages(messages, 40),
	}
	if viewErr != nil {
		resp["messagesError"] = viewErr.Error()
	}
	if sectionErr != nil {
		resp["sectionsError"] = sectionErr.Error()
	}

	path := "state"
	if usage != nil && !agentloop.ContextUsageConversationOnly(usage) && hasContextCategories(usage) {
		resp["contextUsage"] = kernel.RefreshContextUsageMax(usage, policy, modelWindow)
	} else {
		path = "enrich"
		apiTotal := contextUsageTotal(usage)
		cats := agentloop.BuildContextCategories(sections, nil, 0)
		enriched := agentloop.MergeContextUsage(apiTotal, rawMax, cats)
		resp["contextUsage"] = kernel.RefreshContextUsageMax(enriched, policy, modelWindow)
		// 补全后的分项写回状态，下次打开与附着直接可用。
		if enriched != nil {
			_ = m.ctx.Store.UpsertSessionContextUsage(r.Context(), scope.SessionID, enriched)
		}
	}

	writeContextTiming(w, path, loadMs, inspectMs, time.Since(started))
	logContextTiming(scope.SessionID, path, loadMs, inspectMs, time.Since(started))
	httpx.Success(w, resp)
}

func hasContextCategories(usage map[string]any) bool {
	if usage == nil {
		return false
	}
	raw, ok := usage["categories"]
	if !ok {
		return false
	}
	switch typed := raw.(type) {
	case []any:
		return len(typed) > 0
	case []map[string]any:
		return len(typed) > 0
	default:
		return false
	}
}

func contextUsageTotal(usage map[string]any) int {
	if usage == nil {
		return 0
	}
	switch v := usage["totalTokens"].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	default:
		return 0
	}
}

func summarizeContextMessages(messages []map[string]any, limit int) []map[string]any {
	if limit <= 0 {
		limit = 40
	}
	start := 0
	if len(messages) > limit {
		start = len(messages) - limit
	}
	out := make([]map[string]any, 0, min(limit, len(messages)-start))
	for i := start; i < len(messages); i++ {
		msg := messages[i]
		role := "message"
		msgType := ""
		if t, ok := msg["type"].(string); ok {
			msgType = strings.TrimSpace(t)
		}
		if nested, ok := msg["message"].(map[string]any); ok {
			if r, ok := nested["role"].(string); ok && strings.TrimSpace(r) != "" {
				role = strings.TrimSpace(r)
			}
		} else if msgType != "" {
			role = msgType
		}
		idx := i
		if raw, ok := msg["index"]; ok {
			switch v := raw.(type) {
			case int:
				idx = v
			case int64:
				idx = int(v)
			case float64:
				idx = int(v)
			}
		}
		preview := contextMessagePreview(msg)
		item := map[string]any{
			"index":   idx,
			"role":    role,
			"preview": preview,
		}
		if msgType != "" {
			item["type"] = msgType
		}
		if msg["isMeta"] == true {
			item["isMeta"] = true
		}
		out = append(out, item)
	}
	return out
}

// contextMessagePreview 抽出消息正文预览，供 Context 页签 Conversation 详情展示。
func contextMessagePreview(msg map[string]any) string {
	if msg == nil {
		return ""
	}
	if nested, ok := msg["message"].(map[string]any); ok && nested != nil {
		if text := contextContentPreview(nested["content"]); text != "" {
			return text
		}
		if name, ok := nested["name"].(string); ok && strings.TrimSpace(name) != "" {
			return "tool " + strings.TrimSpace(name)
		}
	}
	if text, ok := msg["text"].(string); ok && strings.TrimSpace(text) != "" {
		return trimContextPreview(strings.TrimSpace(text))
	}
	if name, ok := msg["name"].(string); ok && strings.TrimSpace(name) != "" {
		prefix := "tool"
		if t, ok := msg["type"].(string); ok && strings.TrimSpace(t) != "" {
			prefix = strings.TrimSpace(t)
		}
		return prefix + " " + strings.TrimSpace(name)
	}
	return ""
}

func contextContentPreview(content any) string {
	switch typed := content.(type) {
	case string:
		return trimContextPreview(strings.TrimSpace(typed))
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			block, ok := item.(map[string]any)
			if !ok || block == nil {
				continue
			}
			blockType := strings.TrimSpace(fmtString(block["type"]))
			if blockType == "tool_result" {
				continue
			}
			if text := strings.TrimSpace(fmtString(block["text"])); text != "" {
				parts = append(parts, text)
				continue
			}
			if name := strings.TrimSpace(fmtString(block["name"])); name != "" {
				parts = append(parts, blockType+" "+name)
			}
		}
		return trimContextPreview(strings.Join(parts, " "))
	default:
		return ""
	}
}

func fmtString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func trimContextPreview(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	const maxRunes = 280
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes]) + "…"
}

func (m *Module) compactPolicy(ctx context.Context, user, sessionID string) kernel.CompactPolicy {
	if m == nil || m.ctx == nil || m.ctx.Store == nil {
		return kernel.CompactNormal
	}
	if _, err := m.ctx.Store.GetBotBySession(ctx, user, sessionID); err == nil {
		return kernel.CompactBot
	}
	return kernel.CompactNormal
}

func (m *Module) sessionContextWindow(ctx context.Context, user, sessionID string) int {
	if m == nil || m.ctx == nil || m.ctx.Store == nil {
		return 0
	}
	env, err := m.ctx.Store.GetSessionOverrideEnv(ctx, user, sessionID)
	if err != nil || env == nil {
		return 0
	}
	raw := strings.TrimSpace(env[kernel.KeyContextWindow])
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func writeContextTiming(w http.ResponseWriter, path string, loadMs, inspectMs, totalMs time.Duration) {
	w.Header().Set("X-Context-Path", path)
	w.Header().Set("X-Context-View-Ms", strconv.FormatInt(loadMs.Milliseconds(), 10))
	w.Header().Set("X-Context-Inspect-Ms", strconv.FormatInt(inspectMs.Milliseconds(), 10))
	w.Header().Set("X-Context-Total-Ms", strconv.FormatInt(totalMs.Milliseconds(), 10))
}

func logContextTiming(sessionID, path string, loadMs, inspectMs, totalMs time.Duration) {
	log.Printf("sessions/context session=%s path=%s loadMs=%d inspectMs=%d totalMs=%d",
		sessionID, path, loadMs.Milliseconds(), inspectMs.Milliseconds(), totalMs.Milliseconds())
}

func (m *Module) inspectSystemSections(r *http.Request, scope access.Scope) ([]agentloop.SystemSection, error) {
	stored, err := m.ctx.Store.GetSessionOverrideEnv(r.Context(), scope.UserID, scope.SessionID)
	if err != nil {
		return nil, err
	}
	b, err := m.kernel.ResolveSession(r.Context(), scope.UserID, scope.SessionID, stored)
	if err != nil {
		return nil, err
	}
	platform := map[string]string{
		"WS_USER_ID":     scope.UserID,
		"AUTOAI_SESSION": scope.SessionID,
	}
	memory := m.inspectMemory(r, scope, b.Terminal.Workspace)
	if memory.Path != "" {
		platform[kernel.KeyMemory] = memory.Path
	}
	spec, err := m.kernel.BuildRuntimeSpec(r.Context(), b, stored, platform)
	if err != nil {
		env, envErr := m.kernel.SessionEnv(r.Context(), b, stored)
		if envErr != nil {
			return nil, err
		}
		if memory.Path != "" {
			if env == nil {
				env = map[string]string{}
			}
			env[kernel.KeyMemory] = memory.Path
		}
		return agentloop.InspectSystemSectionsFromEnv(env, sessionenv.WorkDir(env)), nil
	}
	return agentloop.InspectSystemSectionsFromSpec(spec, sessionenv.WorkDir(spec.Env), memory), nil
}

func (m *Module) inspectMemory(r *http.Request, scope access.Scope, workspaceRoot string) agentloop.MemoryDoc {
	if m.ctx == nil || m.ctx.Store == nil {
		return agentloop.MemoryDoc{}
	}
	botID, err := m.ctx.Store.SessionBotID(r.Context(), scope.UserID, scope.SessionID)
	if err != nil || botID == "" {
		return agentloop.MemoryDoc{}
	}
	path := kernel.MemoryPath(workspaceRoot, botID)
	if path == "" {
		return agentloop.MemoryDoc{}
	}
	return agentloop.MemoryDoc{Path: path}
}
