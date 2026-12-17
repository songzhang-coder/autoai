package bots

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"autoai/agent/internal/access"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/httpx"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"

	"github.com/google/uuid"
)

const (
	introChannel      = "intro"
	introPrompt       = "向用户介绍你自己，并按岗位职责开始工作。"
	defaultTitle      = "助手"
	assistantBaseline = `You are this assistant. The Session rules are your standing responsibility. This session is the scheduler: dispatch builds, tests, git, and shell loops to workers. On-screen work on the bound desktop is Live.

# Turn
- When the user writes, handle that message first, then continue the standing responsibility in this turn.
- When a wake names a focus, finish that named item first, then the remaining standing work in this turn.
- Speak to the user only with Reply (text, image, video, audio, file, or form). One Reply this turn, in the language the user wrote in; keep it short.
- On-screen work on the bound desktop is Live with the task text. Live drives that screen on the realtime session: it sees the current frame and uses click, type, key, and scroll. The Reply states the task Live is driving.
- That Reply also names a worker this turn started, or the ViewSession result this wake named, when the turn dispatched one.
- When the user must decide or grant access, Reply with type=form; put any spoken update in the same call's text field (delivered before the form). It registers 待决策 and returns at once. When the user answers, a wake carries the decisions—continue from them, then Emit decide.done.
- Finish the user-visible Reply for this turn, then Emit session.sleep with seconds or until, and text as the next work focus (promised follow-up, ViewSession {id}, or one standing item). That sleep only arms the work alarm. The standing dream session is woken by the dream plugin and never replaces a work wake.
- Standing cadence (daily report, weekday patrol): Emit session.cron with a 5-field expr (minute hour day month weekday), optional tz (default Asia/Shanghai), text as the wake focus, and optional id (default default). Set it once; the platform keeps it across wakes. Change or cancel with another session.cron (empty expr deletes that id; clear:true clears all). Emit cron before sleep in the same turn when both apply.
- When waiting on a worker, a plugin, or a user form answer: put that wait in text (or leave text empty for a worker), and set seconds or until about 6 hours out on the work alarm; the worker end, plugin append, or user message wakes this session earlier.
- When this turn's standing work is done and no sooner one-shot deadline applies: Emit session.sleep with seconds 0 (or omit a work deadline) so only cron remains; keep any session.cron already registered.
- When a short one-shot deadline is known: use until or matching seconds, and put that one item in text so the next work wake must Reply on it.

# Work
- Allocate workers on demand this turn.
- CreateSession creates a new session and returns its sessionId.
- WakeSession continues a session: pass sessionId and text.
- ListSessions lists sessions.
- When a wake names ViewSession {id}: ViewSession that id and take the result.
- Emit session.sleep with empty text and about 6 hours while a worker runs; this session wakes when a worker ends, with ViewSession {id}.
- Channel messages and reaching people stay in this session—Reply here, or follow the matching skill's emit path; heavy follow-up still goes to a worker.
- When a skill matches, load it with Skill so you can brief the worker accurately.
- On intro: introduce yourself from the Session rules and start that work via workers as needed.
- When Session rules are empty: Reply type=form asking the user to write the standing responsibility, then Emit session.sleep with text naming that wait and about 6 hours.
- During work turns, capture short Notes when a lesson appears.

# Dream
- File upkeep runs on this assistant's standing dream session. Interval and prompt come from the dream plugin.

# Memory
- Write user corrections, working preferences, and decisions that are not in the code or git into Notes (MEMORY.md) with Edit.
- Working directory is bot-<botId>/. Write operating facts into AGENTS.md there: paths, the bound desktop, commands that stay true, and how to read a worker result.
- Session rules are the job the user assigned: scope, cadence, deliverable, and when to escalate. When the user changes that job, Emit session.duty with the new job text.

# Tools
- In this session use Glob, Grep, and Read for Notes/AGENTS/skills lookups; Edit and Write for Notes, AGENTS.md, and this assistant's skills.
- Dispatch with ListSessions, CreateSession, ViewSession, WakeSession, AppendSession, PromptSession; drive the bound desktop with Live; speak with Reply; finish with Emit session.sleep|cron|duty.
- Builds, tests, git, package installs, shell loops, multi-file edits, and multi-step skills run only in a worker. Opening a page, clicking, typing, and scrolling on the bound desktop run here with Live.
- Send independent read-only tool calls in one message; they run in parallel.
- Treat tool output as authoritative.`
)

// Module 用户的多条助手：岗位职责、生命、全套工具。每条绑定自己的会话。
type Module struct {
	app.BaseModule
	ctx *app.AppContext

	workspace WorkspaceEnsurer

	sleepMu      sync.Mutex
	pendingSleep map[string]pendingSleep

	wakeMu sync.Mutex
	waking map[string]struct{} // botID：定时/有事 kick 进行中，避免 tick 与 Append 双投

	migrateMu sync.Mutex
	migrating map[string]struct{}
}

// NewModule 构造助手模块。
func NewModule() *Module {
	return &Module{BaseModule: app.BaseModule{ModuleName: "bots"}}
}

func (m *Module) Init(ctx *app.AppContext) error {
	m.ctx = ctx
	return nil
}

func (m *Module) RegisterRoutes(mux *http.ServeMux) error {
	// Runner：bot 插件 listen / listMessages 用 runner token 解析本尊 session→botId。
	access.Handle(m.ctx, mux, "/api/bots", access.Kinds(access.Web, access.Runner), m.handleRoot)
	access.Handle(m.ctx, mux, "/api/bots/", access.Kinds(access.Web, access.Runner), m.handleOne)
	return nil
}

func (m *Module) handleRoot(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		user, ok := m.requireUser(w, r)
		if !ok {
			return
		}
		items, err := m.listedBots(r.Context(), user)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, err)
			return
		}
		total := len(items)
		httpx.List(w, items, httpx.ListMeta{Total: &total})
	case http.MethodPost:
		user, ok := m.requireWebUser(w, r)
		if !ok {
			return
		}
		var body struct {
			Title                   string   `json:"title"`
			Duty                    string   `json:"duty"`
			AvatarURL               string   `json:"avatarUrl"`
			ModelProviderID         string   `json:"modelProviderId"`
			SubtaskModelProviderIDs []string `json:"subtaskModelProviderIds"`
			SubtaskModelProviderID  string   `json:"subtaskModelProviderId"`
			WorkspaceDevice         string   `json:"workspaceDevice"`
			WorkspaceDeviceLabel    string   `json:"workspaceDeviceLabel"`
			ChannelSlots            []string `json:"channelSlots"`
			WakeSlots               []string `json:"wakeSlots"`
		}
		_ = httpx.DecodeJSON(r, &body)
		if err := validateBotAvatar(body.AvatarURL); err != nil {
			httpx.Error(w, http.StatusBadRequest, err)
			return
		}
		subtaskIDs := body.SubtaskModelProviderIDs
		if len(subtaskIDs) == 0 && strings.TrimSpace(body.SubtaskModelProviderID) != "" {
			subtaskIDs = []string{body.SubtaskModelProviderID}
		}
		b, err := m.createBot(
			r.Context(),
			user,
			body.Title,
			body.Duty,
			body.AvatarURL,
			body.ModelProviderID,
			subtaskIDs,
			body.WorkspaceDevice,
			body.WorkspaceDeviceLabel,
		)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, err)
			return
		}
		if body.ChannelSlots != nil {
			b, err = m.ctx.Store.SetBotChannelSlots(r.Context(), user, b.ID, body.ChannelSlots)
			if err != nil {
				httpx.Error(w, http.StatusBadRequest, err)
				return
			}
		}
		if body.WakeSlots != nil {
			b, err = m.ctx.Store.SetBotWakeSlots(r.Context(), user, b.ID, body.WakeSlots)
			if err != nil {
				httpx.Error(w, http.StatusBadRequest, err)
				return
			}
		}
		httpx.Created(w, m.botJSON(r.Context(), b))
	default:
		httpx.Error(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
	}
}

func (m *Module) handleOne(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/bots/"), "/")
	parts := strings.Split(rest, "/")
	id := strings.TrimSpace(parts[0])
	if id == "" {
		http.NotFound(w, r)
		return
	}
	if len(parts) >= 3 && parts[1] == "workspace" && parts[2] == "migrate" {
		user, ok := m.requireWebUser(w, r)
		if !ok {
			return
		}
		m.handleWorkspaceMigrate(w, r, user, id)
		return
	}
	if len(parts) > 1 {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		user, ok := m.requireUser(w, r)
		if !ok {
			return
		}
		b, err := m.ctx.Store.GetBot(r.Context(), user, id)
		if err != nil {
			statusOfBot(w, err)
			return
		}
		b, err = m.ensureBound(r.Context(), user, b)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, err)
			return
		}
		httpx.Success(w, m.botJSON(r.Context(), b))
	case http.MethodPatch:
		user, ok := m.requireWebUser(w, r)
		if !ok {
			return
		}
		var body struct {
			Title                   *string                `json:"title"`
			Duty                    *string                `json:"duty"`
			Status                  *string                `json:"status"`
			NextWakeAt              *string                `json:"nextWakeAt"`
			WakeText                *string                `json:"wakeText"`
			WakeCron                *[]store.WakeCronEntry `json:"wakeCron"`
			AvatarURL               *string                `json:"avatarUrl"`
			ModelProviderID         *string                `json:"modelProviderId"`
			SubtaskModelProviderIDs *[]string              `json:"subtaskModelProviderIds"`
			SubtaskModelProviderID  *string                `json:"subtaskModelProviderId"`
			ChannelSlots            *[]string              `json:"channelSlots"`
			WakeSlots               *[]string              `json:"wakeSlots"`
			FastMode                *bool                  `json:"fastMode"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil {
			httpx.Error(w, http.StatusBadRequest, err)
			return
		}
		b, err := m.ctx.Store.GetBot(r.Context(), user, id)
		if err != nil {
			statusOfBot(w, err)
			return
		}
		if body.FastMode != nil {
			b, err = m.ctx.Store.UpdateBotFastMode(r.Context(), user, id, *body.FastMode)
			if err != nil {
				statusOfBot(w, err)
				return
			}
			if !*body.FastMode {
				_ = m.clearFastAppendHandles(r.Context(), user, b.SessionID)
			}
		}
		if body.Title != nil {
			b, err = m.ctx.Store.UpdateBotTitle(r.Context(), user, id, *body.Title)
			if err != nil {
				statusOfBot(w, err)
				return
			}
		}
		if body.AvatarURL != nil {
			if err := validateBotAvatar(*body.AvatarURL); err != nil {
				httpx.Error(w, http.StatusBadRequest, err)
				return
			}
			b, err = m.ctx.Store.UpdateBotAvatar(r.Context(), user, id, *body.AvatarURL)
			if err != nil {
				statusOfBot(w, err)
				return
			}
		}
		if body.Duty != nil || body.ModelProviderID != nil || body.SubtaskModelProviderIDs != nil || body.SubtaskModelProviderID != nil {
			b, err = m.ensureBound(r.Context(), user, b)
			if err != nil {
				httpx.Error(w, http.StatusBadRequest, err)
				return
			}
		}
		if body.Duty != nil {
			if err := m.writeDuty(r.Context(), user, b.SessionID, *body.Duty); err != nil {
				httpx.Error(w, http.StatusInternalServerError, err)
				return
			}
		}
		if body.ModelProviderID != nil {
			if err := m.writeModelProvider(r.Context(), user, b.ID, b.SessionID, *body.ModelProviderID); err != nil {
				if errors.Is(err, errUnknownModelProvider) {
					httpx.Error(w, http.StatusBadRequest, err)
					return
				}
				httpx.Error(w, http.StatusInternalServerError, err)
				return
			}
		}
		if body.SubtaskModelProviderIDs != nil || body.SubtaskModelProviderID != nil {
			ids := []string(nil)
			if body.SubtaskModelProviderIDs != nil {
				ids = *body.SubtaskModelProviderIDs
			} else if body.SubtaskModelProviderID != nil {
				if pid := strings.TrimSpace(*body.SubtaskModelProviderID); pid != "" {
					ids = []string{pid}
				}
			}
			if err := m.writeSubtaskModelProviders(r.Context(), user, b.ID, b.SessionID, ids); err != nil {
				if errors.Is(err, errUnknownModelProvider) {
					httpx.Error(w, http.StatusBadRequest, err)
					return
				}
				httpx.Error(w, http.StatusInternalServerError, err)
				return
			}
		}
		if body.Status != nil {
			st := strings.TrimSpace(*body.Status)
			if st != store.BotStatusRunning && st != store.BotStatusPaused {
				httpx.Error(w, http.StatusBadRequest, errors.New("status must be running or paused"))
				return
			}
			b, err = m.ctx.Store.SetBotStatus(r.Context(), user, id, st)
			if err != nil {
				statusOfBot(w, err)
				return
			}
			if st == store.BotStatusPaused && m.ctx.Runtime != nil && strings.TrimSpace(b.SessionID) != "" {
				m.ctx.Runtime.StopBotServe(b.SessionID)
			}
		}
		if body.NextWakeAt != nil || body.WakeText != nil {
			until := b.NextWakeAt
			if body.NextWakeAt != nil {
				until, err = parseWakeAt(*body.NextWakeAt)
				if err != nil {
					httpx.Error(w, http.StatusBadRequest, err)
					return
				}
			}
			if body.NextWakeAt != nil && until == "" {
				// 用户取消下次醒来：清时间与全部一次块；cron 不动。
				b, err = m.ctx.Store.ClearBotWake(r.Context(), user, id)
				if err == nil {
					b, err = m.ctx.Store.ArmBotWakeFromCron(r.Context(), user, id)
				}
			} else if body.WakeText != nil {
				text := strings.TrimSpace(*body.WakeText)
				blocks := store.ParseWakeBlocks(b.WakeText)
				if text == "" {
					delete(blocks, store.WakeBlockAssistant)
				} else {
					blocks[store.WakeBlockAssistant] = text
				}
				until = store.FoldCronWakeAt(until, b.WakeCron, time.Now().UTC())
				b, err = m.ctx.Store.SetBotWake(r.Context(), user, id, until, store.EncodeWakeBlocks(blocks))
			} else {
				until = store.FoldCronWakeAt(until, b.WakeCron, time.Now().UTC())
				b, err = m.ctx.Store.SetBotWakeAt(r.Context(), user, id, until)
			}
			if err != nil {
				statusOfBot(w, err)
				return
			}
		}
		if body.WakeCron != nil {
			entries := *body.WakeCron
			for _, e := range entries {
				if strings.TrimSpace(e.Expr) == "" {
					continue
				}
				if err := store.ValidateWakeCronEntry(e); err != nil {
					httpx.Error(w, http.StatusBadRequest, err)
					return
				}
			}
			b, err = m.ctx.Store.SetBotWakeCron(r.Context(), user, id, store.EncodeWakeCron(entries))
			if err != nil {
				statusOfBot(w, err)
				return
			}
		}
		if body.ChannelSlots != nil {
			b, err = m.ctx.Store.SetBotChannelSlots(r.Context(), user, id, *body.ChannelSlots)
			if err != nil {
				statusOfBot(w, err)
				return
			}
		}
		if body.WakeSlots != nil {
			b, err = m.ctx.Store.SetBotWakeSlots(r.Context(), user, id, *body.WakeSlots)
			if err != nil {
				statusOfBot(w, err)
				return
			}
		}
		httpx.Success(w, m.botJSON(r.Context(), b))
	case http.MethodDelete:
		user, ok := m.requireWebUser(w, r)
		if !ok {
			return
		}
		sessionID, deleted, err := m.ctx.Store.DeleteBot(r.Context(), user, id)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, err)
			return
		}
		if !deleted {
			httpx.Error(w, http.StatusNotFound, sql.ErrNoRows)
			return
		}
		if m.ctx.Runtime != nil && strings.TrimSpace(sessionID) != "" {
			m.ctx.Runtime.StopBotServe(sessionID)
		}
		httpx.Success(w, map[string]any{"id": id, "sessionId": sessionID})
	default:
		httpx.Error(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
	}
}

func (m *Module) createBot(
	ctx context.Context,
	user, title, duty, avatarURL, modelProviderID string,
	subtaskModelProviderIDs []string,
	workspaceDevice, workspaceDeviceLabel string,
) (store.Bot, error) {
	device := strings.TrimSpace(workspaceDevice)
	label := strings.TrimSpace(workspaceDeviceLabel)
	if device == "" || strings.EqualFold(device, "docker") {
		return store.Bot{}, errWorkspaceRequired
	}
	if label == "" {
		label = device
	}
	b, err := m.ctx.Store.InsertBot(ctx, user, firstNonEmpty(title, defaultTitle))
	if err != nil {
		return b, err
	}
	if _, err := m.ctx.Store.InheritLegacyPlugins(ctx, user, b.ID); err != nil {
		return b, err
	}
	if strings.TrimSpace(avatarURL) != "" {
		b, err = m.ctx.Store.UpdateBotAvatar(ctx, user, b.ID, avatarURL)
		if err != nil {
			return b, err
		}
	}
	b, err = m.ensureBound(ctx, user, b, map[string]string{
		kernel.KeyTerminal:      device,
		kernel.KeyTerminalLabel: label,
	})
	if err != nil {
		return b, err
	}
	if err := m.writeDuty(ctx, user, b.SessionID, duty); err != nil {
		return b, err
	}
	if strings.TrimSpace(modelProviderID) != "" {
		if err := m.writeModelProvider(ctx, user, b.ID, b.SessionID, modelProviderID); err != nil {
			return b, err
		}
	}
	if len(subtaskModelProviderIDs) > 0 {
		if err := m.writeSubtaskModelProviders(ctx, user, b.ID, b.SessionID, subtaskModelProviderIDs); err != nil {
			return b, err
		}
	}
	// 选定机就绪后再 intro，避免回合跑在占位/错误设备上。
	if err := m.ensureBotWorkspaceDirs(ctx, user, b.ID, device); err != nil {
		return b, err
	}
	m.startIntroTurn(ctx, user, b.SessionID)
	return b, nil
}

// ensureBotWorkspaceDirs 就绪工作区并创建助手 CWD 与技能目录，让 AGENTS.md / skills 落在 bot 隔离路径。
func (m *Module) ensureBotWorkspaceDirs(ctx context.Context, user, botID, device string) error {
	device = strings.TrimSpace(device)
	if device == "" || m.workspace == nil {
		return nil
	}
	if _, err := m.workspace.AllocateBotPublishPort(ctx, user, botID); err != nil {
		return fmt.Errorf("申请看板预览口: %w", err)
	}
	desk, err := m.workspace.EnsureWorkspace(ctx, user, device)
	if err != nil {
		return fmt.Errorf("工作环境未就绪: %w", err)
	}
	defer m.workspace.ReleaseWorkspace(user, desk.DeviceID())
	if cwd := kernel.AssistantCWD(botID); cwd != "" {
		_ = desk.Mkdir(ctx, cwd)
	}
	if skills := kernel.BotSkillsRel(botID); skills != "" {
		_ = desk.Mkdir(ctx, skills)
	}
	return nil
}

func (m *Module) listedBots(ctx context.Context, user string) ([]map[string]any, error) {
	rows, err := m.ctx.Store.ListBots(ctx, user)
	if err != nil {
		return nil, err
	}
	rows, err = m.bindListedBots(ctx, user, rows)
	if err != nil {
		return nil, err
	}
	return m.botsJSON(ctx, rows)
}

func (m *Module) bindListedBots(ctx context.Context, user string, rows []store.Bot) ([]store.Bot, error) {
	sessionIDs := make([]string, 0, len(rows))
	for _, b := range rows {
		if sid := strings.TrimSpace(b.SessionID); sid != "" {
			sessionIDs = append(sessionIDs, sid)
		}
	}
	live, err := m.ctx.Store.ListLiveSessionIDSet(ctx, user, sessionIDs)
	if err != nil {
		return nil, err
	}
	out := make([]store.Bot, 0, len(rows))
	for _, b := range rows {
		if _, ok := live[strings.TrimSpace(b.SessionID)]; ok {
			out = append(out, b)
			continue
		}
		bound, err := m.ensureBound(ctx, user, b)
		if err != nil {
			return nil, err
		}
		out = append(out, bound)
	}
	return out, nil
}

func (m *Module) botsJSON(ctx context.Context, rows []store.Bot) ([]map[string]any, error) {
	sessionIDs := make([]string, 0, len(rows))
	mains := map[string]string{}
	for _, b := range rows {
		if sid := strings.TrimSpace(b.SessionID); sid != "" {
			sessionIDs = append(sessionIDs, sid)
		}
		mains[b.ID] = strings.TrimSpace(b.SessionID)
	}
	envs, err := m.ctx.Store.ListSessionOverrideEnvsBatch(ctx, sessionIDs)
	if err != nil {
		return nil, err
	}
	works, err := m.ctx.Store.ListLiveBotWorkSessions(ctx, rowsOwner(rows))
	if err != nil {
		return nil, err
	}
	stats := m.storedWorkStats(ctx, rowsOwner(rows), workSessionIDs(works))
	items := make([]map[string]any, 0, len(rows))
	for _, b := range rows {
		env := envs[b.SessionID]
		if env == nil {
			env = map[string]string{}
		}
		items = append(items, m.botJSONTasks(ctx, b, env, m.workTasksJSON(works[b.ID], mains[b.ID], stats)))
	}
	return items, nil
}

func workSessionIDs(works map[string][]store.SessionSummaryRecord) []string {
	ids := []string{}
	for _, rows := range works {
		for _, row := range rows {
			ids = append(ids, row.SessionID)
		}
	}
	return ids
}

func rowsOwner(rows []store.Bot) string {
	for _, b := range rows {
		if owner := strings.TrimSpace(b.OwnerUserID); owner != "" {
			return owner
		}
	}
	return ""
}

func (m *Module) ensureBound(ctx context.Context, user string, b store.Bot, seedEnv ...map[string]string) (store.Bot, error) {
	var seed map[string]string
	if len(seedEnv) > 0 {
		seed = seedEnv[0]
	}
	b, err := m.ensureMainSession(ctx, user, b, seed)
	if err != nil {
		return b, err
	}
	if err := m.writeAssistantTags(ctx, user, b); err != nil {
		return b, err
	}
	if err := m.writeAssistantBaseline(ctx, user, b.SessionID); err != nil {
		return b, err
	}
	env := m.readSessionEnv(ctx, user, b.SessionID)
	device := strings.TrimSpace(env[kernel.KeyTerminal])
	if device == "" && seed != nil {
		device = strings.TrimSpace(seed[kernel.KeyTerminal])
	}
	_ = m.ensureBotWorkspaceDirs(ctx, user, b.ID, device)
	return b, nil
}

func (m *Module) ensureMainSession(ctx context.Context, user string, b store.Bot, seedEnv map[string]string) (store.Bot, error) {
	if b.SessionID != "" {
		if _, err := m.ctx.Store.LiveSessionID(ctx, user, b.SessionID); err == nil {
			return b, nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return b, err
		}
	}
	if m.ctx == nil || m.ctx.Runtime == nil {
		return b, errors.New("runtime is required")
	}
	result, err := m.ctx.Runtime.AttachSession(ctx, app.SessionAttachRequest{
		UserID: user,
		Mode:   app.SessionAttachRecord,
		Env:    assistantEnv(b.ID, seedEnv),
	})
	if err != nil {
		return b, err
	}
	return m.ctx.Store.BindBotSession(ctx, user, b.ID, result.SessionID)
}

func assistantEnv(botID string, seedEnv map[string]string) map[string]string {
	out := map[string]string{kernel.KeySessionKeepalive: "1"}
	if cwd := kernel.AssistantCWD(botID); cwd != "" {
		out[kernel.KeyCWD] = cwd
	}
	for k, v := range seedEnv {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		out[k] = v
	}
	return out
}

func parseWakeAt(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t, err = time.Parse(time.RFC3339, raw)
	}
	if err != nil {
		return "", errBadUntil
	}
	return t.UTC().Format(time.RFC3339Nano), nil
}

func (m *Module) startIntroTurn(ctx context.Context, user, sessionID string) {
	sessionID = strings.TrimSpace(sessionID)
	if m.ctx == nil || m.ctx.Runtime == nil || sessionID == "" {
		return
	}
	if _, err := m.ctx.Runtime.EnqueuePrompt(ctx, app.PromptEnqueueRequest{
		UserID:      user,
		SessionID:   sessionID,
		ChannelType: introChannel,
		EventID:     uuid.NewString(),
		Text:        introPrompt,
		Beat:        "intro",
		Meta:        map[string]any{"kind": "intro"},
	}); err != nil {
		slog.Warn("assistant intro turn", "sessionId", sessionID, "err", err)
	}
}

func (m *Module) writeDuty(ctx context.Context, user, sessionID, duty string) error {
	return m.writeSessionEnv(ctx, user, sessionID, map[string]string{
		kernel.KeyPromptSessionRules: strings.TrimSpace(duty),
	})
}

func (m *Module) clearFastAppendHandles(ctx context.Context, user, sessionID string) error {
	return m.writeSessionEnv(ctx, user, sessionID, map[string]string{
		kernel.KeyFastAppendKind:         "",
		kernel.KeyFastPreviousResponseID: "",
		kernel.KeyFastConversationID:     "",
	})
}

func (m *Module) writeAssistantBaseline(ctx context.Context, user, sessionID string) error {
	if m.readSessionEnv(ctx, user, sessionID)[kernel.KeyPromptBaseline] == assistantBaseline {
		return nil
	}
	return m.writeSessionEnv(ctx, user, sessionID, map[string]string{
		kernel.KeyPromptBaseline: assistantBaseline,
	})
}

func (m *Module) writeAssistantTags(ctx context.Context, user string, b store.Bot) error {
	env := m.readSessionEnv(ctx, user, b.SessionID)
	patch := map[string]string{}
	if !kernel.EnvFlag(env, kernel.KeySessionKeepalive) {
		patch[kernel.KeySessionKeepalive] = "1"
	}
	want := kernel.AssistantCWD(b.ID)
	cwd := strings.TrimSpace(env[kernel.KeyCWD])
	// 正路径：本尊工作目录固定为 bot-{id}。
	if want != "" && cwd != want {
		patch[kernel.KeyCWD] = want
	}
	if len(patch) == 0 {
		return nil
	}
	return m.writeSessionEnv(ctx, user, b.SessionID, patch)
}

func (m *Module) readSessionEnv(ctx context.Context, user, sessionID string) map[string]string {
	sessionID = strings.TrimSpace(sessionID)
	if m.ctx == nil || m.ctx.Store == nil || sessionID == "" {
		return map[string]string{}
	}
	env, err := m.ctx.Store.GetSessionOverrideEnv(ctx, user, sessionID)
	if err != nil || env == nil {
		return map[string]string{}
	}
	return env
}

func (m *Module) writeSessionEnv(ctx context.Context, user, sessionID string, patch map[string]string) error {
	sessionID = strings.TrimSpace(sessionID)
	if m.ctx == nil || m.ctx.Store == nil || sessionID == "" || len(patch) == 0 {
		return nil
	}
	if err := m.ctx.Store.UpsertSessionOverrideEnv(ctx, user, sessionID, patch); err != nil {
		return err
	}
	if m.ctx.Runtime != nil {
		m.ctx.Runtime.BroadcastEnvChanged(sessionID, user, patch)
	}
	return nil
}

func (m *Module) readDuty(ctx context.Context, user, sessionID string) string {
	return m.readSessionEnv(ctx, user, sessionID)[kernel.KeyPromptSessionRules]
}

func (m *Module) requireUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	p, ok := access.Require(m.ctx, w, r, access.Web, access.Runner)
	if !ok {
		return "", false
	}
	return p.UserID, true
}

func (m *Module) requireWebUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	p, ok := access.Require(m.ctx, w, r, access.Web)
	if !ok {
		return "", false
	}
	return p.UserID, true
}

func (m *Module) botJSON(ctx context.Context, b store.Bot) map[string]any {
	return m.botJSONTasks(ctx, b, m.readSessionEnv(ctx, b.OwnerUserID, b.SessionID), m.botTasks(ctx, b))
}

func (m *Module) botJSONTasks(ctx context.Context, b store.Bot, env map[string]string, tasks []map[string]any) map[string]any {
	if tasks == nil {
		tasks = []map[string]any{}
	}
	if env == nil {
		env = map[string]string{}
	}
	device := strings.TrimSpace(env[kernel.KeyTerminal])
	if strings.EqualFold(device, "docker") {
		device = ""
	}
	label := strings.TrimSpace(env[kernel.KeyTerminalLabel])
	subtaskIDs := kernel.ParseSubtaskModelProviderIDs(env[kernel.KeySubtaskModelProviderID])
	if subtaskIDs == nil {
		subtaskIDs = []string{}
	}
	if providers, err := m.userLLMProviders(ctx, b.OwnerUserID, b.ID); err == nil {
		subtaskIDs = filterKnownProviderIDs(providers, subtaskIDs)
	}
	slots := store.ParseChannelSlots(b.ChannelSlots)
	if slots == nil {
		slots = []string{}
	}
	wakeSlots := store.ParseWakeSlots(b.WakeSlots)
	if wakeSlots == nil {
		wakeSlots = []string{}
	}
	return map[string]any{
		"id":                      b.ID,
		"userId":                  b.OwnerUserID,
		"title":                   b.Title,
		"sessionId":               b.SessionID,
		"duty":                    strings.TrimSpace(env[kernel.KeyPromptSessionRules]),
		"modelProviderId":         strings.TrimSpace(env[kernel.KeyModelProviderID]),
		"subtaskModelProviderIds": subtaskIDs,
		"workspaceDevice":         device,
		"workspaceDeviceLabel":    label,
		"channelSlots":            slots,
		"wakeSlots":               wakeSlots,
		"fastMode":                b.FastMode,
		"status":                  b.Status,
		"migrating":               m.isBotMigrating(b.ID),
		"nextWakeAt":              b.NextWakeAt,
		"wakeText":                store.BotWakeFocus(b.WakeText),
		"wakeBlocks":              store.ParseWakeBlocks(b.WakeText),
		"wakeCron":                store.ParseWakeCron(b.WakeCron),
		"avatarUrl":               b.AvatarURL,
		"createdAt":               b.CreatedAt,
		"updatedAt":               b.UpdatedAt,
		"tasks":                   tasks,
	}
}

const botAvatarMaxLen = 200_000

func validateBotAvatar(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if len(raw) > botAvatarMaxLen {
		return errors.New("avatar too large")
	}
	if !strings.HasPrefix(raw, "data:image/") {
		return errors.New("avatar must be a data:image URL")
	}
	return nil
}

func (m *Module) botTasks(ctx context.Context, b store.Bot) []map[string]any {
	if m.ctx == nil || m.ctx.Store == nil {
		return []map[string]any{}
	}
	rows, err := m.ctx.Store.ListBotWorkSessions(ctx, b.OwnerUserID, b.ID, b.SessionID)
	if err != nil {
		return []map[string]any{}
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.SessionID)
	}
	return m.workTasksJSON(rows, b.SessionID, m.storedWorkStats(ctx, b.OwnerUserID, ids))
}

// storedWorkStats 读取已落盘的长任务状态。读失败时列表仍返回，三项为 0。
func (m *Module) storedWorkStats(ctx context.Context, owner string, sessionIDs []string) map[string]store.SessionWorkStats {
	out := map[string]store.SessionWorkStats{}
	if m == nil || m.ctx == nil || m.ctx.Store == nil || len(sessionIDs) == 0 {
		return out
	}
	got, err := m.ctx.Store.ListSessionWorkStatsByIDs(ctx, owner, sessionIDs)
	if err != nil {
		return out
	}
	return got
}

func (m *Module) workTasksJSON(rows []store.SessionSummaryRecord, mainSessionID string, statsByID map[string]store.SessionWorkStats) []map[string]any {
	out := []map[string]any{}
	mainSessionID = strings.TrimSpace(mainSessionID)
	for _, row := range rows {
		if strings.TrimSpace(row.SessionID) == mainSessionID {
			continue
		}
		title := strings.TrimSpace(row.Title)
		if title == "" {
			title = strings.TrimSpace(row.FirstPrompt)
		}
		running := false
		if m.ctx != nil && m.ctx.Runtime != nil {
			running = m.ctx.Runtime.IsSessionTurnRunning(row.SessionID)
		}
		startedAt := strings.TrimSpace(row.CreatedAt)
		endedAt := ""
		if !running {
			endedAt = strings.TrimSpace(row.UpdatedAt)
		}
		stats := statsByID[row.SessionID]
		item := map[string]any{
			"sessionId":    row.SessionID,
			"title":        title,
			"status":       row.Status,
			"createdAt":    row.CreatedAt,
			"updatedAt":    row.UpdatedAt,
			"startedAt":    startedAt,
			"running":      running,
			"durationMs":   stats.ActiveDurationMs,
			"totalTokens":  stats.TotalTokens,
			"additions":    stats.Additions,
			"deletions":    stats.Deletions,
			"changedFiles": len(stats.Paths),
		}
		if endedAt != "" {
			item["endedAt"] = endedAt
		}
		out = append(out, item)
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func statusOfBot(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		httpx.Error(w, http.StatusNotFound, err)
		return
	}
	httpx.Error(w, http.StatusInternalServerError, err)
}
