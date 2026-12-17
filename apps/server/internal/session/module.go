package session

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"autoai/agent/internal/access"
	"autoai/agent/internal/auth"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/httpx"
	commonstore "autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/runner"
)

// Module 承载会话查询、回放、覆盖配置和模型配置 API。
// agent 概念已移除：所有会话归属与鉴权按 owner_user_id 单租户。
// model providers 走环境变量，tools 默认，不再读 agent_configs。
type Module struct {
	app.BaseModule
	ctx    *app.AppContext
	kernel *kernel.Kernel
	blobs  *blobStore
}

// NewModule 创建 session 领域模块；会话环境的读写经插件内核按归属判定。
func NewModule(k *kernel.Kernel) *Module {
	return &Module{BaseModule: app.BaseModule{ModuleName: "session"}, kernel: k, blobs: newBlobStore("")}
}

// Init 保存模块上下文，所有请求都通过上下文访问运行时和存储。
func (m *Module) Init(ctx *app.AppContext) error {
	m.ctx = ctx
	return nil
}

// RegisterRoutes 注册会话及系统配置相关路由。
func (m *Module) RegisterRoutes(mux *http.ServeMux) error {
	access.Handle(m.ctx, mux, "/api/sessions", access.Kinds(access.Web), m.handleSessions)
	access.Handle(m.ctx, mux, "/api/sessions/archive", access.Kinds(access.Web), m.handleSessionArchive)
	access.Handle(m.ctx, mux, "/api/sessions/recall", access.Kinds(access.Web), m.handleRecall)
	access.Handle(m.ctx, mux, "/api/sessions/replay", access.Kinds(access.Web, access.Runner), m.handleReplay)
	access.Handle(m.ctx, mux, "/api/sessions/overrides", access.Kinds(access.Web), m.handleOverrides)
	access.Handle(m.ctx, mux, "/api/sessions/plugin-calls", access.Kinds(access.Web, access.Runner), m.handlePluginCalls)
	access.Handle(m.ctx, mux, "/api/sessions/events", access.Kinds(access.Web, access.Runner), m.handleSessionEvent)
	access.Handle(m.ctx, mux, "/api/sessions/context", access.Kinds(access.Web), m.handleContext)
	access.Handle(m.ctx, mux, "/api/sessions/code-changes", access.Kinds(access.Web), m.handleCodeChanges)
	access.Handle(m.ctx, mux, "/api/session/blobs", access.Kinds(access.Web), m.handleBlobs)
	access.Handle(m.ctx, mux, "/api/session/blobs/", access.Kinds(access.Web, access.Runner), m.handleBlobItem)
	return nil
}

// handleSessions 查询或更新会话列表。
func (m *Module) handleSessions(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet, http.MethodPost, http.MethodDelete) {
		return
	}
	user, ok := m.requireWebUser(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		m.listSessions(w, r, user)
	case http.MethodPost:
		m.createSession(w, r, user)
	case http.MethodDelete:
		m.closeSession(w, r)
	}
}

// listSessions 返回历史会话列表（按 owner_user_id 单租户过滤）。
func (m *Module) listSessions(w http.ResponseWriter, r *http.Request, user string) {
	limit, err := intFromQuery(r, "limit")
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	offset, err := intFromQuery(r, "offset")
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	q := commonstore.SessionListQuery{
		Limit:  limit,
		Offset: offset,
	}
	sessions, err := m.ctx.Store.QuerySessionSummaries(r.Context(), user, q)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	ids := make([]string, 0, len(sessions))
	for _, s := range sessions {
		ids = append(ids, s.SessionID)
	}
	envs, err := m.ctx.Store.ListSessionOverrideEnvsBatch(r.Context(), ids)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	items := make([]map[string]any, 0, len(sessions))
	for _, s := range sessions {
		item := m.sessionListItemFromDB(s)
		attachWorkspaceCapsule(item, envs[s.SessionID])
		for k, v := range kernel.SessionTagFields(envs[s.SessionID]) {
			item[k] = v
		}
		items = append(items, item)
	}
	total := len(items)
	httpx.List(w, items, httpx.ListMeta{Total: &total})
}

// createSession 创建一个可由 WebSocket 附着的会话记录。
// 首条提示词建会话时可带 firstPrompt，立刻写入摘要供列表标题兜底。
func (m *Module) createSession(w http.ResponseWriter, r *http.Request, user string) {
	var body struct {
		UserID      string `json:"userId"`
		SessionID   string `json:"sessionId"`
		Keepalive   bool   `json:"keepalive"`
		FirstPrompt string `json:"firstPrompt"`
	}
	_ = httpx.DecodeJSON(r, &body)
	if strings.TrimSpace(body.UserID) != "" && strings.TrimSpace(body.UserID) != user {
		httpx.Error(w, http.StatusForbidden, errors.New("userId 与当前登录用户不一致"))
		return
	}
	body.UserID = user
	result, err := m.ctx.Runtime.AttachSession(r.Context(), app.SessionAttachRequest{
		UserID:    body.UserID,
		SessionID: body.SessionID,
		Mode:      app.SessionAttachRecord,
		Env:       kernel.SessionTagPatch(body.Keepalive),
	})
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	if err := m.ctx.Store.EnsureSessionFirstPrompt(r.Context(), result.UserID, result.SessionID, body.FirstPrompt); err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	item := map[string]any{"sessionId": result.SessionID, "userId": result.UserID, "botId": ""}
	if env, err := m.ctx.Store.GetSessionOverrideEnv(r.Context(), result.UserID, result.SessionID); err == nil {
		for k, v := range kernel.SessionTagFields(env) {
			item[k] = v
		}
	}
	httpx.Success(w, item)
}

// closeSession 删除 DB 会话事件并解除运行时附着。
func (m *Module) closeSession(w http.ResponseWriter, r *http.Request) {
	scope, ok := access.RequireSession(m.ctx, w, r, r.URL.Query().Get("sessionId"), access.Web)
	if !ok {
		return
	}
	sessionID := scope.SessionID
	deleted, err := m.ctx.Store.DeleteSessionData(r.Context(), scope.UserID, sessionID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	if !deleted {
		httpx.Error(w, http.StatusNotFound, errors.New("session not found"))
		return
	}
	if m.ctx.Config.AgentsRoot != "" {
		runner.ClearCursorACPSessionID(m.ctx.Config.AgentsRoot, sessionID)
	}
	if err := m.ctx.Runtime.DetachSession(r.Context(), sessionID); err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	httpx.NoContent(w)
}

// handleSessionArchive 归档 / 取消归档会话。
//
// 归档只写 sessions.archived_at：事件、标题、覆盖配置全部保留，列表查询过滤掉，
// 与 DELETE /api/sessions 的物理删除区分开（左栏按钮已改为「归档」）。
// POST = 归档，DELETE = 取消归档。
func (m *Module) handleSessionArchive(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodPost, http.MethodDelete) {
		return
	}
	scope, ok := access.RequireSession(m.ctx, w, r, r.URL.Query().Get("sessionId"), access.Web)
	if !ok {
		return
	}
	sessionID, owner := scope.SessionID, scope.UserID
	archived := r.Method != http.MethodDelete
	var changed bool
	var err error
	if archived {
		changed, err = m.ctx.Store.ArchiveSession(r.Context(), owner, sessionID)
	} else {
		changed, err = m.ctx.Store.RestoreSession(r.Context(), owner, sessionID)
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	if !changed {
		httpx.Error(w, http.StatusNotFound, errors.New("session not found"))
		return
	}
	httpx.Success(w, map[string]any{"sessionId": sessionID, "archived": archived})
}

// handleRecall 撤回用户输入：main run 从 body.index 起的消息移出时间线与模型上下文，正在进行的 turn 一并停下。
// index 为 -1 表示消息仍在本地回显、尚未进入时间线。
func (m *Module) handleRecall(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodPost) {
		return
	}
	scope, ok := access.RequireSession(m.ctx, w, r, r.URL.Query().Get("sessionId"), access.Web)
	if !ok {
		return
	}
	var body struct {
		Index int `json:"index"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	if err := m.ctx.Runtime.RecallUserMessage(r.Context(), scope.UserID, scope.SessionID, body.Index); err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	httpx.NoContent(w)
}

// handleReplay 从 Go DB 读取折叠后的 v3 envelope（默认 compact），供 UI 历史回放。
func (m *Module) handleReplay(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet) {
		return
	}
	scope, ok := access.RequireSession(m.ctx, w, r, r.URL.Query().Get("sessionId"), access.Web, access.Runner)
	if !ok {
		return
	}
	sessionID, owner := scope.SessionID, scope.UserID
	compactRaw := strings.TrimSpace(r.URL.Query().Get("compact"))
	compact := compactRaw != "0" && !strings.EqualFold(compactRaw, "false")
	history := commonstore.NewSessionHistory(m.ctx.Store)
	var page commonstore.SessionEventsPage
	var err error
	if compact {
		limit := 0
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if n, parseErr := strconv.Atoi(raw); parseErr == nil {
				limit = n
			}
		}
		fullRaw := strings.TrimSpace(r.URL.Query().Get("full"))
		wantFull := fullRaw == "1" || strings.EqualFold(fullRaw, "true")
		opts := commonstore.CompactedReplayPageOptions{
			Limit:  limit,
			Before: strings.TrimSpace(r.URL.Query().Get("before")),
			After:  strings.TrimSpace(r.URL.Query().Get("after")),
			From:   strings.TrimSpace(r.URL.Query().Get("from")),
			Full:   wantFull,
		}
		railRaw := strings.TrimSpace(r.URL.Query().Get("rail"))
		wantRail := railRaw == "1" || strings.EqualFold(railRaw, "true")
		if wantRail {
			rail, railErr := history.LoadBotRailPage(r.Context(), owner, sessionID, opts)
			if railErr != nil {
				httpx.Error(w, http.StatusInternalServerError, railErr)
				return
			}
			entries := rail.Entries
			if entries == nil {
				entries = []commonstore.BotRailEntry{}
			}
			resp := map[string]any{
				"entries":    entries,
				"hasMore":    rail.HasMore,
				"nextBefore": rail.NextBefore,
				"source":     "db",
				"rail":       true,
				"compact":    true,
			}
			if cu, cuErr := m.ctx.Store.GetSessionContextUsage(r.Context(), sessionID); cuErr == nil && cu != nil {
				resp["contextUsage"] = cu
			} else if rail.ContextUsage != nil {
				resp["contextUsage"] = rail.ContextUsage
			}
			httpx.Success(w, resp)
			return
		}
		// botIm：独立 bot_im_messages，SQL 末尾分页。
		botImRaw := strings.TrimSpace(r.URL.Query().Get("botIm"))
		wantBotIm := botImRaw == "1" || strings.EqualFold(botImRaw, "true")
		if wantBotIm {
			im, imErr := history.LoadBotImPage(r.Context(), owner, sessionID, opts.Limit, opts.Before)
			if imErr != nil {
				httpx.Error(w, http.StatusInternalServerError, imErr)
				return
			}
			messages := im.Messages
			if messages == nil {
				messages = []commonstore.BotImMessage{}
			}
			httpx.Success(w, map[string]any{
				"messages":   messages,
				"hasMore":    im.HasMore,
				"nextBefore": im.NextBefore,
				"source":     "bot_im",
				"botIm":      true,
				"compact":    true,
			})
			return
		}
		page, err = history.LoadCompactedReplayPage(r.Context(), owner, sessionID, opts)
	} else {
		page, err = history.LoadEvents(r.Context(), owner, sessionID)
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	if page.Compact {
		messages := page.Messages
		if messages == nil {
			messages = []map[string]any{}
		}
		units := page.Units
		if units == nil {
			units = []map[string]any{}
		}
		resp := map[string]any{
			"messageCount":         page.MessageCount,
			"items":                messages,
			"messages":             messages,
			"units":                units,
			"messageSnapshotCount": len(messages),
			"hasMore":              page.HasMore,
			"nextBefore":           page.NextBefore,
			"nextAfter":            page.NextAfter,
			"source":               "db",
			"compact":              true,
			"rawEventCount":        page.RawEventCount,
		}
		if cu, cuErr := m.ctx.Store.GetSessionContextUsage(r.Context(), sessionID); cuErr == nil && cu != nil {
			resp["contextUsage"] = cu
		} else if page.ContextUsage != nil {
			resp["contextUsage"] = page.ContextUsage
		}
		httpx.Success(w, resp)
		return
	}
	httpx.Success(w, map[string]any{
		"messageCount":  len(page.Envelopes),
		"envelopes":     page.Envelopes,
		"hasMore":       page.HasMore,
		"nextBefore":    page.NextBefore,
		"nextAfter":     page.NextAfter,
		"source":        "db",
		"compact":       false,
		"rawEventCount": page.RawEventCount,
		"envelopeCount": len(page.Envelopes),
	})
}

func (m *Module) sessionListItemFromDB(summary commonstore.SessionSummaryRecord) map[string]any {
	createdAt := parseSessionTimeMillis(summary.CreatedAt)
	lastModified := int64(0)
	if parsed := parseSessionTimeMillis(summary.UpdatedAt); parsed != nil {
		lastModified = *parsed
	}
	// 标题字段语义对齐前端：customTitle 仅用户改名，aiTitle 为模型生成；无标题时前端用 firstPrompt 兜底。
	title := strings.TrimSpace(summary.Title)
	customTitle := ""
	aiTitle := ""
	if title != "" {
		if strings.EqualFold(strings.TrimSpace(summary.TitleSource), commonstore.TitleSourceUser) {
			customTitle = title
		} else {
			aiTitle = title
		}
	}
	return map[string]any{
		"id":           summary.SessionID,
		"userId":       summary.OwnerUserID,
		"botId":        commonstore.NormalizeSessionBotID(summary.BotID),
		"lastModified": lastModified,
		"eventCount":   summary.EventCount,
		"customTitle":  customTitle,
		"aiTitle":      aiTitle,
		"firstPrompt":  summary.FirstPrompt,
		"createdAt":    createdAt,
		"running":      m.isSessionTurnRunning(summary.SessionID),
		"status":       summary.Status,
		"lastError":    summary.LastError,
	}
}

// attachWorkspaceCapsule 把会话 env 里的工作空间写成列表胶囊字段。
func attachWorkspaceCapsule(item map[string]any, env map[string]string) {
	if item == nil {
		return
	}
	device := ""
	label := ""
	if env != nil {
		device = strings.TrimSpace(env["WS_WORKSPACE_DEVICE"])
		label = strings.TrimSpace(env["WS_WORKSPACE_DEVICE_LABEL"])
	}
	if label == "" {
		switch {
		case device == "" || strings.EqualFold(device, "docker"):
			label = "Linux" // 旧 docker id 展示为 Linux；装配层会迁移为平台设备 id
		default:
			label = device
		}
	}
	item["workspaceDevice"] = device
	item["workspaceLabel"] = label
}

// isSessionTurnRunning 以当前 turn 为准报告 running；Runtime 未就绪时视为未运行。
func (m *Module) isSessionTurnRunning(sessionID string) bool {
	if m.ctx == nil || m.ctx.Runtime == nil {
		return false
	}
	return m.ctx.Runtime.IsSessionTurnRunning(sessionID)
}

func parseSessionTimeMillis(raw string) *int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		ms := t.UnixMilli()
		return &ms
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		ms := t.UnixMilli()
		return &ms
	}
	return nil
}

// handleOverrides 读取或写入会话级环境覆盖配置。
func (m *Module) handleOverrides(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet, http.MethodPut, http.MethodPost, http.MethodPatch, http.MethodDelete) {
		return
	}
	scope, ok := access.RequireSession(m.ctx, w, r, r.URL.Query().Get("sessionId"), access.Web)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		m.readOverrides(w, r, scope)
	case http.MethodDelete:
		if err := m.ctx.Store.Exec(r.Context(), `DELETE FROM session_overrides WHERE session_id = $1 AND owner_user_id = $2`, scope.SessionID, scope.UserID); err != nil {
			httpx.Error(w, http.StatusBadRequest, err)
			return
		}
		httpx.NoContent(w)
	default:
		m.writeOverrides(w, r, scope)
	}
}

// sessionWorkspaceFixer 会话绑定终端失效时换成可用云桌面（channel.Manager 实现）。
type sessionWorkspaceFixer interface {
	FixSessionWorkspace(ctx context.Context, userID, sessionID string) error
}

// readOverrides 返回会话环境视图：平台保留键与已安装插件声明的键，插件设置投影与模型键，密钥只以引用出现。
func (m *Module) readOverrides(w http.ResponseWriter, r *http.Request, scope access.Scope) {
	sessionID, owner := scope.SessionID, scope.UserID
	if fixer, ok := m.ctx.Runtime.(sessionWorkspaceFixer); ok && fixer != nil {
		if err := fixer.FixSessionWorkspace(r.Context(), owner, sessionID); err != nil {
			httpx.Error(w, http.StatusBadGateway, err)
			return
		}
	}
	stored, err := m.ctx.Store.GetSessionOverrideEnv(r.Context(), owner, sessionID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, err)
		return
	}
	b, err := m.kernel.ResolveSession(r.Context(), owner, sessionID, stored)
	if err != nil {
		httpx.Error(w, http.StatusBadGateway, err)
		return
	}
	env, err := m.kernel.SessionEnv(r.Context(), b, stored)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	httpx.Success(w, map[string]any{"sessionId": sessionID, "userId": owner, "env": env})
}

// writeOverrides 合并写入会话环境（空串删除该键）。caller 为发起写入的插件页，空串表示用户经宿主写入；
// 写入按写入后会话终端的解析结果判定归属。终端解析失败时（如客户端离线）只接受用户对平台保留键的写入。
// 写入后广播会话环境视图的变化。
func (m *Module) writeOverrides(w http.ResponseWriter, r *http.Request, scope access.Scope) {
	sessionID, owner := scope.SessionID, scope.UserID
	var body struct {
		Env    map[string]string `json:"env"`
		Caller string            `json:"caller"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	if body.Env == nil {
		httpx.Error(w, http.StatusBadRequest, errors.New("env is required"))
		return
	}
	changed, err := m.kernel.WriteSessionEnv(r.Context(), owner, sessionID, body.Caller, body.Env)
	if err != nil {
		httpx.Error(w, sessionEnvWriteStatus(err), err)
		return
	}
	if len(changed) > 0 && m.ctx.Runtime != nil {
		m.ctx.Runtime.BroadcastEnvChanged(sessionID, owner, changed)
	}
	httpx.Success(w, map[string]any{"sessionId": sessionID, "userId": owner})
}

func sessionEnvWriteStatus(err error) int {
	var envErr kernel.ErrEnvWrite
	var notInstalled kernel.ErrPluginNotInstalled
	var terminal kernel.ErrSessionTerminal
	switch {
	case errors.As(err, &envErr), errors.As(err, &notInstalled):
		return http.StatusForbidden
	case errors.As(err, &terminal):
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}

// Start 启动会话模块；prompt 执行由 channel manager 统一队列驱动。
func (m *Module) Start(ctx context.Context) error {
	_ = ctx
	return nil
}

func intFromQuery(r *http.Request, key string) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return 0, nil
	}
	n := 0
	for _, ch := range raw {
		if ch < '0' || ch > '9' {
			return 0, errors.New(key + " must be a non-negative integer")
		}
		n = n*10 + int(ch-'0')
	}
	return n, nil
}

func (m *Module) requireWebUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	p, ok := access.Require(m.ctx, w, r, access.Web)
	if !ok {
		return "", false
	}
	user := p.UserID
	if err := auth.RequireMatchingQueryUserID(r, user); err != nil {
		httpx.Error(w, http.StatusForbidden, err)
		return "", false
	}
	return user, true
}
