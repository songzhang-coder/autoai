package channel

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"time"

	"autoai/agent/internal/access"
	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/common/wsx"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"

	"github.com/google/uuid"
)

// ListHostTools 实现 RuntimeManager：列出指定平台 MCP 的工具。
// computer 按用户当前工作环境能力裁剪，会话可空；host / session 须已附着会话。
func (m *Manager) ListHostTools(ctx context.Context, sessionID string, server app.PlatformMCP) ([]app.HostToolInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	sessionID = NormalizeSessionID(sessionID)
	userID := m.computerUserID(ctx, sessionID)
	if server != app.PlatformMCPComputer {
		if sessionID == "" {
			return nil, errors.New("sessionId is required")
		}
		if _, ok := m.sessionInfo(sessionID); !ok {
			return nil, errors.New("session is not attached")
		}
	}
	if userID == "" {
		return nil, errors.New("userId is required")
	}
	list, err := m.platformMCPTools(userID, server)
	if err != nil {
		return nil, err
	}
	out := make([]app.HostToolInfo, 0, len(list))
	for _, t := range list {
		out = append(out, app.HostToolInfo{
			Name:        t.Name(),
			Description: t.Description(),
			InputSchema: tools.WithReasonProp(t.InputSchema()),
			ReadOnly:    t.ReadOnly(),
		})
	}
	return out, nil
}

// CallHostTool 实现 RuntimeManager：按名调用指定平台 MCP 的工具。
// computer 按「用户 + 当前工作环境」执行，会话可空；host / session 须已附着会话。
func (m *Manager) CallHostTool(ctx context.Context, sessionID string, server app.PlatformMCP, name string, input map[string]any) (app.HostToolCallResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	sessionID = NormalizeSessionID(sessionID)
	name = strings.TrimSpace(name)
	if name == "" {
		return app.HostToolCallResult{Content: "tool name is required", IsError: true}, nil
	}
	userID := m.computerUserID(ctx, sessionID)

	var tc *tools.Context
	if server == app.PlatformMCPComputer {
		if sessionID != "" {
			if sess, ok := m.sessionInfo(sessionID); ok {
				var err error
				tc, err = m.hostToolContext(ctx, sessionID, sess)
				if err != nil {
					return app.HostToolCallResult{}, err
				}
			}
		}
		if tc == nil {
			if userID == "" {
				return app.HostToolCallResult{}, errors.New("未选择工作环境")
			}
			tc = m.userComputerContext(ctx, userID, input)
		} else {
			m.fillWorkspaceEnv(ctx, tc, userID, sessionID, input)
		}
	} else {
		if sessionID == "" {
			return app.HostToolCallResult{}, errors.New("sessionId is required")
		}
		sess, ok := m.sessionInfo(sessionID)
		if !ok {
			return app.HostToolCallResult{}, errors.New("session is not attached")
		}
		var err error
		tc, err = m.hostToolContext(ctx, sessionID, sess)
		if err != nil {
			return app.HostToolCallResult{}, err
		}
		userID = sess.UserID
	}

	list, err := m.platformMCPTools(userID, server)
	if err != nil {
		return app.HostToolCallResult{}, err
	}
	var t tools.Tool
	for _, cand := range list {
		if strings.EqualFold(cand.Name(), name) {
			t = cand
			break
		}
	}
	if t == nil {
		return app.HostToolCallResult{Content: "unknown " + string(server) + " tool: " + name, IsError: true}, nil
	}
	if input == nil {
		input = map[string]any{}
	}
	run := func() tools.Result { return t.Call(ctx, input, tc) }
	var res tools.Result
	if server == app.PlatformMCPComputer {
		res = tools.CallWithPluginMCPView(tc, plugins.ComputerMCPPath, name, input, run)
	} else {
		res = run()
	}
	out := app.HostToolCallResult{Content: res.Content, IsError: res.IsError}
	for _, img := range res.Images {
		out.Images = append(out.Images, app.HostToolImage{MIME: img.MIME, Base64: img.Base64})
	}
	return out, nil
}

// platformMCPTools 按平台 MCP 返回工具目录。
func (m *Manager) platformMCPTools(userID string, server app.PlatformMCP) ([]tools.Tool, error) {
	switch server {
	case app.PlatformMCPHost:
		return tools.HostTools(), nil
	case app.PlatformMCPComputer:
		return tools.FilterRemoteByCaps(tools.RemoteTools(), m.userRemoteCaps(userID)), nil
	case app.PlatformMCPSession:
		return tools.SessionTools(), nil
	default:
		return nil, errors.New("unknown platform mcp: " + string(server))
	}
}

// computerUserID computer MCP 的登录用户：有会话从会话取，无会话从请求上下文取。
func (m *Manager) computerUserID(ctx context.Context, sessionID string) string {
	if sessionID != "" {
		if sess, ok := m.sessionInfo(sessionID); ok {
			return strings.TrimSpace(sess.UserID)
		}
	}
	if p, ok := access.PrincipalFrom(ctx); ok {
		return strings.TrimSpace(p.UserID)
	}
	return ""
}

func inputDeviceID(input map[string]any) string {
	if input == nil {
		return ""
	}
	s, _ := input["deviceId"].(string)
	return strings.TrimSpace(s)
}

// currentWorkspaceDevice 当前工作环境：调用方 deviceId，否则会话环境，再退最近助手本尊的工作空间。
func (m *Manager) currentWorkspaceDevice(ctx context.Context, userID, sessionID string, input map[string]any) string {
	if id := inputDeviceID(input); id != "" {
		return id
	}
	if sessionID != "" {
		if env, err := m.sessionOverrideEnv(ctx, userID, sessionID); err == nil {
			if id := strings.TrimSpace(env[desktop.EnvWorkspaceDevice]); id != "" && !strings.EqualFold(id, "docker") {
				return id
			}
		}
	}
	if m.store == nil {
		return ""
	}
	device, _, err := m.store.LatestChatWorkspaceDevice(ctx, userID)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(device)
}

// fillWorkspaceEnv 会话上下文缺工作环境时按当前选择补齐。
func (m *Manager) fillWorkspaceEnv(ctx context.Context, tc *tools.Context, userID, sessionID string, input map[string]any) {
	if tc == nil {
		return
	}
	if tc.Env == nil {
		tc.Env = map[string]string{}
	}
	if strings.TrimSpace(tc.Env[desktop.EnvWorkspaceDevice]) != "" {
		return
	}
	if id := m.currentWorkspaceDevice(ctx, userID, sessionID, input); id != "" {
		tc.Env[desktop.EnvWorkspaceDevice] = id
	}
}

// userComputerContext 无附着会话时按登录用户 + 当前工作环境组装 computer 工具上下文。
func (m *Manager) userComputerContext(ctx context.Context, userID string, input map[string]any) *tools.Context {
	env := map[string]string{}
	if id := m.currentWorkspaceDevice(ctx, userID, "", input); id != "" {
		env[desktop.EnvWorkspaceDevice] = id
	}
	return &tools.Context{
		UserID:     userID,
		Env:        env,
		DesktopOps: m.desktopOps(),
	}
}

// userRemoteCaps 用户全部在线工作环境的能力并集（rc2 / cdp），供 computer MCP 目录裁剪。
func (m *Manager) userRemoteCaps(userID string) []string {
	userID = strings.TrimSpace(userID)
	if userID == "" || m.desktop == nil {
		return nil
	}
	views, err := m.desktop.ListTerminals(userID)
	if err != nil {
		return nil
	}
	have := map[string]bool{}
	var out []string
	for _, v := range views {
		if !v.Online {
			continue
		}
		for _, c := range v.Capabilities {
			c = strings.ToLower(strings.TrimSpace(c))
			if c != "rc2" && c != "cdp" {
				continue
			}
			if have[c] {
				continue
			}
			have[c] = true
			out = append(out, c)
		}
	}
	return out
}

// workspaceEnvironmentsPrompt 拼进 Cursor / AgentLoop 系统提示的工作环境段。
func (m *Manager) workspaceEnvironmentsPrompt(userID string, env map[string]string) string {
	userID = strings.TrimSpace(userID)
	var list []tools.TerminalInfo
	if userID != "" && m.desktop != nil {
		if views, err := m.desktop.ListTerminals(userID); err == nil {
			list = make([]tools.TerminalInfo, 0, len(views))
			for _, v := range views {
				list = append(list, tools.TerminalInfo{
					ID:           v.ID,
					Kind:         v.Kind,
					DisplayName:  v.DisplayName,
					Label:        v.Label,
					Hostname:     v.Hostname,
					OS:           v.OS,
					Online:       v.Online,
					WorkspaceOk:  v.WorkspaceOk,
					Capabilities: v.Capabilities,
				})
			}
		}
	}
	return strings.TrimSpace(tools.FormatEnvironmentsPrompt(env, list))
}

// desktopOps 把终端列表与跨设备 Ensure/Release 接到 computer MCP 工具。
func (m *Manager) desktopOps() tools.DesktopOps {
	return tools.DesktopOps{
		ListTerminals: func(userID string) ([]tools.TerminalInfo, error) {
			if m.desktop == nil {
				return nil, errors.New("runtime manager is required")
			}
			views, err := m.desktop.ListTerminals(userID)
			if err != nil {
				return nil, err
			}
			out := make([]tools.TerminalInfo, 0, len(views))
			for _, v := range views {
				out = append(out, tools.TerminalInfo{
					ID:           v.ID,
					Kind:         v.Kind,
					DisplayName:  v.DisplayName,
					Label:        v.Label,
					Hostname:     v.Hostname,
					OS:           v.OS,
					Online:       v.Online,
					WorkspaceOk:  v.WorkspaceOk,
					Capabilities: v.Capabilities,
				})
			}
			return out, nil
		},
		EnsureDesktop: func(ctx context.Context, userID, deviceID string) (desktop.Desktop, error) {
			return m.EnsureDevice(ctx, userID, deviceID)
		},
		ReleaseDesktop: func(userID, deviceID string) {
			m.ReleaseWorkspace(userID, deviceID)
		},
	}
}

// sessionPackages 会话绑定终端上的插件解析结果。
func (m *Manager) sessionPackages(ctx context.Context, sessionID, userID string) ([]plugins.Package, error) {
	env, err := m.sessionOverrideEnv(ctx, userID, sessionID)
	if err != nil {
		return nil, err
	}
	bundle, err := m.kernel.ResolveSession(ctx, userID, sessionID, env)
	if err != nil {
		return nil, err
	}
	return bundle.Packages(), nil
}

// hostExecTarget 是 Cursor 会话运行期间 autoai-host 工具的执行面：会话占用的工作空间、Agent 所见 CWD 与会话环境。
type hostExecTarget struct {
	desk desktop.Desktop
	cwd  string
	env  map[string]string
}

// bindHostExec 在 Cursor 进程启动时登记会话执行面，供 autoai-host 的 Computer*/OpenUrl 等工具操控同一工作空间。
func (m *Manager) bindHostExec(sessionID string, target hostExecTarget) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hostExec == nil {
		m.hostExec = map[string]hostExecTarget{}
	}
	m.hostExec[sessionID] = target
}

// unbindHostExec 在 Cursor 进程退出、归还工作空间时撤销登记；仅当登记的仍是同一工作空间时删除，避免误删新进程的登记。
func (m *Manager) unbindHostExec(sessionID string, desk desktop.Desktop) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.hostExec[sessionID]; ok && cur.desk == desk {
		delete(m.hostExec, sessionID)
	}
}

// formDeliverySession 长任务上的表单改到本尊会话：待决策记在本尊，channel.reply 才能进已绑定的IM通道。
func formDeliverySession(sessionID, assistantID string, longTask bool) string {
	assistantID = strings.TrimSpace(assistantID)
	if !longTask || assistantID == "" || assistantID == sessionID {
		return sessionID
	}
	return assistantID
}

func formReplySession(sessionID, assistantID string, longTask bool, data map[string]any) string {
	kind := strings.ToLower(strings.TrimSpace(stringValue(data["kind"], "")))
	if kind != tools.ReplyKindForm {
		return sessionID
	}
	return formDeliverySession(sessionID, assistantID, longTask)
}

func formEventSession(sessionID, assistantID, event string, longTask bool) string {
	if strings.TrimSpace(event) != "decide.add" {
		return sessionID
	}
	return formDeliverySession(sessionID, assistantID, longTask)
}

// assistantSessionForForm 长任务返回本尊 sessionId。本尊未附着时用 headless 挂上，decide.add 才能投递。
func (m *Manager) assistantSessionForForm(ctx context.Context, userID, sessionID string) string {
	sessionID = NormalizeSessionID(sessionID)
	if m == nil || m.store == nil || !m.sessionIsLongTask(userID, sessionID) {
		return sessionID
	}
	botID, err := m.store.SessionBotID(ctx, userID, sessionID)
	if err != nil || strings.TrimSpace(botID) == "" {
		return sessionID
	}
	bot, err := m.store.GetBot(ctx, userID, strings.TrimSpace(botID))
	if err != nil {
		return sessionID
	}
	assistant := NormalizeSessionID(bot.SessionID)
	if assistant == "" || assistant == sessionID {
		return sessionID
	}
	if _, ok := m.sessionInfo(assistant); ok {
		return assistant
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, err := m.AttachSession(ctx, app.SessionAttachRequest{
		UserID: userID, SessionID: assistant, Mode: app.SessionAttachHeadless,
	}); err != nil {
		slog.Warn("form delivery attach", "sessionId", sessionID, "assistant", assistant, "err", err)
		return sessionID
	}
	return assistant
}

// hostToolContext 组装 autoai-host 工具的执行上下文：
// AgentLoop 会话直接复用会话内置工具的上下文；Cursor 会话用启动时登记的执行面。
// 绑定页签的插件工具调用统一经 Manager 推给该会话的页面。
func (m *Manager) hostToolContext(ctx context.Context, sessionID string, sess app.SessionAttachResult) (*tools.Context, error) {
	emit := func(ev tools.PluginCallEvent) { m.pushPluginCall(sessionID, sess.UserID, ev) }
	reply := func(data map[string]any) {
		assistant := ""
		longTask := false
		if strings.EqualFold(strings.TrimSpace(stringValue(data["kind"], "")), tools.ReplyKindForm) {
			assistant = m.assistantSessionForForm(ctx, sess.UserID, sessionID)
			longTask = assistant != sessionID
		}
		m.pushChannelReply(formReplySession(sessionID, assistant, longTask, data), sess.UserID, data)
	}
	emitEvent := func(callCtx context.Context, event string, payload map[string]any, mode string) (tools.EventOutcome, error) {
		assistant := ""
		longTask := false
		if strings.TrimSpace(event) == "decide.add" {
			assistant = m.assistantSessionForForm(callCtx, sess.UserID, sessionID)
			longTask = assistant != sessionID
		}
		target := formEventSession(sessionID, assistant, event, longTask)
		return m.toolEventEmitter(target)(callCtx, event, payload, mode)
	}
	ops := m.sessionOps(sessionID)
	deskOps := m.desktopOps()
	if be := m.backendForSession(sessionID); be != nil && be.Alive() {
		if tc, ok := be.HostToolContext(emit); ok {
			tc.EmitEvent = emitEvent
			tc.EmitChannelReply = reply
			tc.SessionOps = ops
			tc.DesktopOps = deskOps
			return tc, nil
		}
	}
	pkgs, err := m.sessionPackages(ctx, sessionID, sess.UserID)
	if err != nil {
		return nil, err
	}
	tc := &tools.Context{
		SessionID:        sessionID,
		UserID:           sess.UserID,
		EnabledPlugins:   pkgs,
		PluginAction:     m.runPluginAction,
		EmitPluginCall:   emit,
		EmitChannelReply: reply,
		EmitEvent:        emitEvent,
		SessionOps:       ops,
		DesktopOps:       deskOps,
	}
	m.mu.RLock()
	target, ok := m.hostExec[sessionID]
	m.mu.RUnlock()
	if ok {
		tc.Desktop = target.desk
		tc.CWD = target.cwd
		tc.Env = target.env
		return tc, nil
	}
	if env, err := m.sessionOverrideEnv(ctx, sess.UserID, sessionID); err == nil {
		tc.Env = env
	}
	return tc, nil
}

// sessionOps 把 Store / AttachSession 接到 session MCP 工具。callerSessionID 是本尊时，创建的长任务挂到该助手下。
func (m *Manager) sessionOps(callerSessionID string) tools.SessionOps {
	return tools.SessionOps{
		List: func(ctx context.Context, userID string, p tools.SessionListParams) ([]map[string]any, error) {
			rows, assistantID, err := m.listSessionOpRows(ctx, userID, callerSessionID, p)
			if err != nil {
				return nil, err
			}
			ids := make([]string, 0, len(rows))
			for _, row := range rows {
				ids = append(ids, row.SessionID)
			}
			envs, err := m.store.ListSessionOverrideEnvsBatch(ctx, ids)
			if err != nil {
				return nil, err
			}
			out := make([]map[string]any, 0, len(rows))
			for _, row := range rows {
				item := sessionSummaryItem(row, m.IsSessionTurnRunning(row.SessionID), envs[row.SessionID])
				if assistantID != "" && row.SessionID == assistantID {
					item["assistant"] = true
				}
				out = append(out, item)
			}
			return out, nil
		},
		Create: func(ctx context.Context, userID string, p tools.SessionCreateParams) (map[string]any, error) {
			if _, err := m.store.GetBotBySession(ctx, userID, callerSessionID); err == nil {
				return m.createWorkerSession(ctx, userID, callerSessionID, p.SessionID)
			} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			return m.createPlainSession(ctx, userID, p)
		},
		View: func(ctx context.Context, userID string, p tools.SessionViewParams) (map[string]any, error) {
			owner, err := m.store.ResolveSessionOwnerUser(ctx, p.SessionID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return nil, err
				}
				return nil, err
			}
			if owner != userID {
				return nil, sql.ErrNoRows
			}
			page, err := store.NewSessionHistory(m.store).LoadCompactedReplayPage(ctx, userID, p.SessionID, store.CompactedReplayPageOptions{
				Limit:  p.Limit,
				Before: p.Before,
				After:  p.After,
			})
			if err != nil {
				return nil, err
			}
			messages := page.Messages
			if messages == nil {
				messages = []map[string]any{}
			}
			out := map[string]any{
				"sessionId":    p.SessionID,
				"items":        messages,
				"messages":     messages,
				"messageCount": page.MessageCount,
				"hasMore":      page.HasMore,
				"nextBefore":   page.NextBefore,
				"nextAfter":    page.NextAfter,
				"compact":      true,
			}
			if cu, err := m.store.GetSessionContextUsage(ctx, p.SessionID); err == nil && cu != nil {
				out["contextUsage"] = cu
			} else if page.ContextUsage != nil {
				out["contextUsage"] = page.ContextUsage
			}
			out["operatedFiles"] = m.ListSessionFilePaths(ctx, userID, p.SessionID)
			return out, nil
		},
		Prompt: func(ctx context.Context, userID string, p tools.SessionPromptParams) (map[string]any, error) {
			return m.enqueueSessionIngress(ctx, userID, p, "")
		},
		Wake: func(ctx context.Context, userID string, p tools.SessionPromptParams) (map[string]any, error) {
			return m.enqueueSessionIngress(ctx, userID, p, "wake")
		},
		Append: func(ctx context.Context, userID string, p tools.SessionPromptParams) (map[string]any, error) {
			return m.appendSessionWake(ctx, userID, p)
		},
	}
}

// enqueueSessionIngress 与 WS prompt/wake 同语义：空 Beat 开口可 Steer。
// 本尊的 wake 走急件块；工人会话直接入队。
func (m *Manager) enqueueSessionIngress(ctx context.Context, userID string, p tools.SessionPromptParams, beat string) (map[string]any, error) {
	sessionID := strings.TrimSpace(p.SessionID)
	text := strings.TrimSpace(p.Text)
	if sessionID == "" {
		return nil, errors.New("sessionId is required")
	}
	if text == "" {
		return nil, errors.New("text is required")
	}
	owner, err := m.store.ResolveSessionOwnerUser(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if owner != userID {
		return nil, sql.ErrNoRows
	}
	beat = strings.TrimSpace(beat)
	if beat == "wake" && m.sessionIsAssistant(userID, sessionID) {
		return m.wakeAssistantSession(ctx, userID, sessionID, text)
	}
	return m.openScheduledTurn(ctx, userID, sessionID, text, beat)
}

// wakeAssistantSession 本尊的 Wake：先写入急件块。忙则留块等当前轮结束；空闲则清闹钟再开轮。
func (m *Manager) wakeAssistantSession(ctx context.Context, userID, sessionID, text string) (map[string]any, error) {
	if m.life == nil {
		return nil, errors.New("assistant life unavailable")
	}
	if err := m.life.AppendWake(ctx, userID, sessionID, "session", text); err != nil {
		return nil, err
	}
	if m.sessionHasActivePromptJob(sessionID) {
		m.pushBotWakeChanged(ctx, userID, sessionID)
		return map[string]any{"sessionId": sessionID, "appended": true}, nil
	}
	if err := m.disarmAssistantAlarm(ctx, userID, sessionID); err != nil {
		return nil, err
	}
	out, err := m.openScheduledTurn(ctx, userID, sessionID, text, "wake")
	if err != nil || scheduledRunID(out) == "" {
		if wakeErr := m.life.AppendWake(ctx, userID, sessionID, "session", text); wakeErr != nil && err == nil {
			err = wakeErr
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (m *Manager) createWorkerSession(ctx context.Context, userID, assistantSessionID, taskID string) (map[string]any, error) {
	if m.life == nil {
		return nil, errors.New("long task unavailable")
	}
	sessionID, err := m.life.OpenWorker(ctx, userID, assistantSessionID, taskID)
	if err != nil {
		return nil, err
	}
	botID, err := m.store.SessionBotID(ctx, userID, sessionID)
	if err != nil {
		return nil, err
	}
	return sessionOpItem(ctx, m.store, userID, sessionID, botID), nil
}

func (m *Manager) createPlainSession(ctx context.Context, userID string, p tools.SessionCreateParams) (map[string]any, error) {
	result, err := m.AttachSession(ctx, app.SessionAttachRequest{
		UserID:    userID,
		SessionID: p.SessionID,
		Mode:      app.SessionAttachRecord,
		Env:       kernel.SessionTagPatch(p.Keepalive),
	})
	if err != nil {
		return nil, err
	}
	return sessionOpItem(ctx, m.store, result.UserID, result.SessionID, ""), nil
}

func sessionOpItem(ctx context.Context, st *store.Store, userID, sessionID, botID string) map[string]any {
	item := map[string]any{"sessionId": sessionID, "userId": userID, "botId": botID}
	if st == nil {
		return item
	}
	if env, err := st.GetSessionOverrideEnv(ctx, userID, sessionID); err == nil {
		for k, v := range kernel.SessionTagFields(env) {
			item[k] = v
		}
	}
	return item
}

// disarmAssistantAlarm 清掉共享闹钟，保留唤醒词块。没有绑定的助手时直接返回。
func (m *Manager) disarmAssistantAlarm(ctx context.Context, userID, sessionID string) error {
	b, err := m.store.GetBotBySession(ctx, userID, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = m.store.SetBotWakeAt(ctx, userID, b.ID, "")
	return err
}

func (m *Manager) openScheduledTurn(ctx context.Context, userID, sessionID, text, beat string) (map[string]any, error) {
	runID, err := m.EnqueuePrompt(ctx, app.PromptEnqueueRequest{
		UserID:      userID,
		SessionID:   sessionID,
		ChannelType: "scheduled",
		EventID:     uuid.NewString(),
		Text:        text,
		Beat:        beat,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"sessionId": sessionID, "runId": runID}, nil
}

func scheduledRunID(out map[string]any) string {
	if out == nil {
		return ""
	}
	id, _ := out["runId"].(string)
	return strings.TrimSpace(id)
}

// appendSessionWake 与 WS type=append 同语义：只追加本通道下次醒来块。
func (m *Manager) appendSessionWake(ctx context.Context, userID string, p tools.SessionPromptParams) (map[string]any, error) {
	sessionID := strings.TrimSpace(p.SessionID)
	text := strings.TrimSpace(p.Text)
	if sessionID == "" {
		return nil, errors.New("sessionId is required")
	}
	if text == "" {
		return nil, errors.New("text is required")
	}
	owner, err := m.store.ResolveSessionOwnerUser(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if owner != userID {
		return nil, sql.ErrNoRows
	}
	if m.life == nil {
		return nil, errors.New("assistant life unavailable")
	}
	if err := m.life.AppendWake(ctx, userID, sessionID, "session", text); err != nil {
		return nil, err
	}
	m.pushBotWakeChanged(ctx, userID, sessionID)
	return map[string]any{"sessionId": sessionID, "appended": true}, nil
}

// listSessionOpRows 本尊调用时列名下长任务。长任务调用时列本尊和其它长任务，本尊行带 assistant。
func (m *Manager) listSessionOpRows(ctx context.Context, userID, callerSessionID string, p tools.SessionListParams) ([]store.SessionSummaryRecord, string, error) {
	if bot, err := m.store.GetBotBySession(ctx, userID, callerSessionID); err == nil {
		rows, err := m.store.ListBotWorkSessions(ctx, userID, bot.ID, bot.SessionID)
		if err != nil {
			return nil, "", err
		}
		return pageSessionRows(rows, p.Limit, p.Offset), bot.SessionID, nil
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, "", err
	}
	botID, err := m.store.SessionBotID(ctx, userID, callerSessionID)
	if err != nil {
		return nil, "", err
	}
	if botID != "" {
		bot, err := m.store.GetBot(ctx, userID, botID)
		if err != nil {
			return nil, "", err
		}
		rows, err := m.store.ListBotWorkSessions(ctx, userID, bot.ID, callerSessionID)
		if err != nil {
			return nil, "", err
		}
		return pageSessionRows(rows, p.Limit, p.Offset), bot.SessionID, nil
	}
	rows, err := m.store.QuerySessionSummaries(ctx, userID, store.SessionListQuery{
		Limit:  p.Limit,
		Offset: p.Offset,
	})
	return rows, "", err
}

func pageSessionRows(rows []store.SessionSummaryRecord, limit, offset int) []store.SessionSummaryRecord {
	if offset > len(rows) {
		return []store.SessionSummaryRecord{}
	}
	rows = rows[offset:]
	if limit > 0 && limit < len(rows) {
		rows = rows[:limit]
	}
	return rows
}

func sessionSummaryItem(summary store.SessionSummaryRecord, running bool, env map[string]string) map[string]any {
	title := strings.TrimSpace(summary.Title)
	customTitle, aiTitle := "", ""
	if title != "" {
		if strings.EqualFold(strings.TrimSpace(summary.TitleSource), store.TitleSourceUser) {
			customTitle = title
		} else {
			aiTitle = title
		}
	}
	item := map[string]any{
		"id":           summary.SessionID,
		"userId":       summary.OwnerUserID,
		"botId":        store.NormalizeSessionBotID(summary.BotID),
		"customTitle":  customTitle,
		"aiTitle":      aiTitle,
		"firstPrompt":  summary.FirstPrompt,
		"createdAt":    sessionTimeMillis(summary.CreatedAt),
		"lastModified": sessionTimeMillis(summary.UpdatedAt),
		"eventCount":   summary.EventCount,
		"status":       summary.Status,
		"lastError":    summary.LastError,
		"running":      running,
	}
	for k, v := range kernel.SessionTagFields(env) {
		item[k] = v
	}
	return item
}

func sessionTimeMillis(raw string) any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t.UnixMilli()
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UnixMilli()
	}
	return nil
}

// pushPluginCall 把插件工具调用阶段推给会话页面：start/result 进历史（页签重开后可回看），progress 只走实时。
func (m *Manager) pushPluginCall(sessionID, owner string, ev tools.PluginCallEvent) {
	data := map[string]any{
		"callId": ev.CallID,
		"plugin": ev.Plugin,
		"action": ev.Action,
		"view":   ev.View,
		"phase":  ev.Phase,
	}
	if ev.ToolUseID != "" {
		data["toolUseId"] = ev.ToolUseID
	}
	if ev.Input != nil {
		data["input"] = ev.Input
	}
	if ev.Chunk != "" {
		data["chunk"] = ev.Chunk
	}
	if ev.Output != nil {
		data["output"] = ev.Output
	}
	if ev.Error != "" {
		data["error"] = ev.Error
	}
	if toolType := strings.TrimSpace(ev.ToolType); toolType != "" {
		data["toolType"] = toolType
	}
	typ := "plugin.call"
	if ev.Phase == tools.PluginCallProgress {
		typ = "plugin.call.progress"
	}
	if err := m.pushEnvelope(sessionID, wsx.NewRunnerEvent(sessionID, owner, typ, data)); err != nil {
		slog.Warn("plugin call push failed", "sessionId", sessionID, "plugin", ev.Plugin, "action", ev.Action, "phase", ev.Phase, "err", err)
	}
}

// pushChannelIngress 入站预览：忙时 Steer 尚未写成 item.completed 时，IM 先出用户气泡（只推不落）。
func (m *Manager) pushChannelIngress(sessionID, owner, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if err := m.pushEnvelope(sessionID, wsx.NewRunnerEvent(sessionID, owner, TypeChannelIngress, map[string]any{
		"text": text,
	})); err != nil {
		slog.Warn("channel ingress push failed", "sessionId", sessionID, "err", err)
	}
}

// pushBotWakeChanged append 写入块表后推下次醒来快照，面板与闹钟入口即时刷新。
func (m *Manager) pushBotWakeChanged(ctx context.Context, owner, sessionID string) {
	owner, sessionID = strings.TrimSpace(owner), NormalizeSessionID(sessionID)
	if owner == "" || sessionID == "" || m.store == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	b, err := m.store.GetBotBySession(ctx, owner, sessionID)
	if err != nil {
		return
	}
	if err := m.pushEnvelope(sessionID, wsx.NewRunnerEvent(sessionID, owner, TypeBotWakeChanged, map[string]any{
		"id":         b.ID,
		"sessionId":  b.SessionID,
		"nextWakeAt": b.NextWakeAt,
		"wakeText":   store.BotWakeFocus(b.WakeText),
		"wakeBlocks": store.ParseWakeBlocks(b.WakeText),
		"wakeCron":   store.ParseWakeCron(b.WakeCron),
	})); err != nil {
		slog.Warn("bot wake changed push failed", "sessionId", sessionID, "err", err)
	}
}

// pushChannelReply 把 Reply 工具的一条用户可见消息推给通道 listen（落库 + WS）。
func (m *Manager) pushChannelReply(sessionID, owner string, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	if err := m.pushEnvelope(sessionID, wsx.NewRunnerEvent(sessionID, owner, TypeChannelReply, data)); err != nil {
		slog.Warn("channel reply push failed", "sessionId", sessionID, "kind", data["kind"], "err", err)
	} else if channelReplyDelivers(data) {
		m.markChannelReplyOK(sessionID)
	}
	// 语音交接中：仅当本 Reply 属于交接 run 时口述回 Omni。
	if m.voiceHub != nil {
		kind, _ := data["kind"].(string)
		text, _ := data["text"].(string)
		if strings.EqualFold(strings.TrimSpace(kind), "text") && strings.TrimSpace(text) != "" {
			m.voiceHub.SpeakHandoffReply(sessionID, text, m.activePromptRunID(sessionID))
		}
	}
}

// channelReplyDelivers 判断这条 channel.reply 是否算对用户开口（IM 会画出来）。
func channelReplyDelivers(data map[string]any) bool {
	kind := strings.ToLower(strings.TrimSpace(stringValue(data["kind"], "")))
	switch kind {
	case tools.ReplyKindText:
		return strings.TrimSpace(stringValue(data["text"], "")) != ""
	case tools.ReplyKindImage, tools.ReplyKindVideo, tools.ReplyKindAudio, tools.ReplyKindFile:
		return strings.TrimSpace(stringValue(data["path"], "")) != "" || strings.TrimSpace(stringValue(data["absPath"], "")) != ""
	case tools.ReplyKindForm:
		return true
	default:
		return false
	}
}

func (m *Manager) markChannelReplyOK(sessionID string) {
	if m == nil {
		return
	}
	sessionID = NormalizeSessionID(sessionID)
	if sessionID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.turnState(sessionID).ChannelReplyOK = true
}
