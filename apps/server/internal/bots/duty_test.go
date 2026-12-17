package bots

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/testdb"
)

func TestAssistantBaselineHasLongTaskPath(t *testing.T) {
	if !strings.Contains(assistantBaseline, "This session is the scheduler") {
		t.Fatalf("assistant baseline missing scheduler role: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "CreateSession") || !strings.Contains(assistantBaseline, "WakeSession") || !strings.Contains(assistantBaseline, "session.sleep") || !strings.Contains(assistantBaseline, "ViewSession") {
		t.Fatalf("assistant baseline missing dispatch path: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "Allocate workers on demand") || strings.Contains(assistantBaseline, "本轮派工") {
		t.Fatalf("assistant baseline missing on-demand allocate path: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "CreateSession creates a new session") || strings.Contains(assistantBaseline, "does not name a worker sessionId") {
		t.Fatalf("assistant baseline missing create-session path: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "Channel messages and reaching people stay in this session") || !strings.Contains(assistantBaseline, "matching skill's emit path") {
		t.Fatalf("assistant baseline missing channel path: %q", assistantBaseline)
	}
	if strings.Contains(assistantBaseline, "Emit im.reply") || strings.Contains(assistantBaseline, "This session is the orchestrator") {
		t.Fatalf("assistant baseline still has reply/orchestrator detour: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "Notes") || !strings.Contains(assistantBaseline, "session.duty") || !strings.Contains(assistantBaseline, "AGENTS.md") {
		t.Fatalf("assistant baseline missing memory path: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "operating facts") || !strings.Contains(assistantBaseline, "Session rules are the job the user assigned") {
		t.Fatalf("assistant baseline missing duty/AGENTS split: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "# Dream") || !strings.Contains(assistantBaseline, "standing dream session") || !strings.Contains(assistantBaseline, "dream plugin") {
		t.Fatalf("assistant baseline missing dream path: %q", assistantBaseline)
	}
	if strings.Contains(assistantBaseline, "On dream turns, follow # Dream") || strings.Contains(assistantBaseline, "remote-control") || strings.Contains(assistantBaseline, "does not take dream turns") {
		t.Fatalf("assistant baseline still carries the dream agenda: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "Reply with type=form") || !strings.Contains(assistantBaseline, "same call's text field") {
		t.Fatalf("assistant baseline missing form path: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "Speak to the user only with Reply") {
		t.Fatalf("assistant baseline missing Reply path: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "handle that message first") || !strings.Contains(assistantBaseline, "ListSessions") || !strings.Contains(assistantBaseline, "sleep with empty text") {
		t.Fatalf("assistant baseline missing drain path: %q", assistantBaseline)
	}
	if strings.Contains(assistantBaseline, "Keep tool calls") || strings.Contains(assistantBaseline, "within 20") {
		t.Fatalf("assistant baseline must not soft-cap tool calls: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "next work focus") || !strings.Contains(assistantBaseline, "Finish the user-visible Reply") || !strings.Contains(assistantBaseline, "only arms the work alarm") {
		t.Fatalf("assistant baseline missing sleep-with-focus path: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "session.cron") || !strings.Contains(assistantBaseline, "5-field expr") {
		t.Fatalf("assistant baseline missing cron path: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "only cron remains") || !strings.Contains(assistantBaseline, "about 6 hours") || !strings.Contains(assistantBaseline, "waiting on a worker") {
		t.Fatalf("assistant baseline missing long-sleep path: %q", assistantBaseline)
	}
	if strings.Contains(assistantBaseline, "本轮派工") || !strings.Contains(assistantBaseline, "WakeSession continues a session") || strings.Contains(assistantBaseline, "including after a normal end") || strings.Contains(assistantBaseline, "asks to continue") {
		t.Fatalf("assistant baseline missing continue-session path: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "ViewSession that id and take the result") {
		t.Fatalf("assistant baseline missing view-result path: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "finish that named item first") || !strings.Contains(assistantBaseline, "never replaces a work wake") {
		t.Fatalf("assistant baseline missing wake-focus narrowing: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "In this session use Glob, Grep, and Read") || !strings.Contains(assistantBaseline, "ListSessions lists sessions") || !strings.Contains(assistantBaseline, "run only in a worker") {
		t.Fatalf("assistant baseline missing tool split path: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "independent read-only tool calls in one message") {
		t.Fatalf("assistant baseline missing parallel read-only path: %q", assistantBaseline)
	}
	if !strings.Contains(assistantBaseline, "One Reply this turn") || !strings.Contains(assistantBaseline, "On-screen work on the bound desktop is Live") {
		t.Fatalf("assistant baseline missing live desktop path: %q", assistantBaseline)
	}
	if strings.Contains(assistantBaseline, "Short tasks:") || strings.Contains(assistantBaseline, "do them in this session") {
		t.Fatalf("assistant baseline still keeps short-task local work: %q", assistantBaseline)
	}
	if strings.Contains(assistantBaseline, "use Bash for builds, tests, git, and package installs") {
		t.Fatalf("assistant baseline must not keep in-session Bash builds path: %q", assistantBaseline)
	}
}

func TestAssistantCursorPrefixCarriesLongTaskPath(t *testing.T) {
	env := map[string]string{
		kernel.KeyPromptBaseline:     assistantBaseline,
		kernel.KeyPromptSessionRules: "负责IM的消息处理。",
		kernel.KeyMemory:             "/home/autoai/.autoai/bots/b1/MEMORY.md",
	}
	got := kernel.CursorPromptPrefix("Session environment:\nCWD=/work", env, "")
	if !strings.HasPrefix(got, assistantBaseline) {
		t.Fatalf("prefix should start with baseline:\n%s", got)
	}
	if !strings.Contains(got, "This session is the scheduler") || !strings.Contains(got, "Allocate workers on demand") {
		t.Fatalf("scheduler dispatch path missing:\n%s", got)
	}
	if !strings.Contains(got, "负责IM的消息处理。") {
		t.Fatalf("duty missing:\n%s", got)
	}
	if !strings.Contains(got, "## Notes\nPath: /home/autoai/.autoai/bots/b1/MEMORY.md") {
		t.Fatalf("notes path missing:\n%s", got)
	}
}

func TestWriteDutyToSessionEnv(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "duty-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if err := m.writeDuty(ctx, user, sid, "  值班处理告警  "); err != nil {
		t.Fatal(err)
	}
	env, err := s.GetSessionOverrideEnv(ctx, user, sid)
	if err != nil {
		t.Fatal(err)
	}
	if env[kernel.KeyPromptSessionRules] != "值班处理告警" {
		t.Fatalf("duty=%q env=%v", env[kernel.KeyPromptSessionRules], env)
	}
	if err := m.writeDuty(ctx, user, sid, "  "); err != nil {
		t.Fatal(err)
	}
	env, err = s.GetSessionOverrideEnv(ctx, user, sid)
	if err != nil {
		t.Fatal(err)
	}
	if env[kernel.KeyPromptSessionRules] != "" {
		t.Fatalf("cleared duty still present: %v", env)
	}
}

func TestWriteAssistantBaseline(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "base-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	sid := "sess-" + user
	if err := m.writeAssistantBaseline(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	env, err := s.GetSessionOverrideEnv(ctx, user, sid)
	if err != nil {
		t.Fatal(err)
	}
	if env[kernel.KeyPromptBaseline] != assistantBaseline {
		t.Fatalf("baseline=%q", env[kernel.KeyPromptBaseline])
	}
}

// TestAllowWakeWritesCurrentBaseline 本尊醒来前把会话里的基线对齐到当前平台文案。
func TestAllowWakeWritesCurrentBaseline(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "base-wake-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertSessionOverrideEnv(ctx, user, sid, map[string]string{
		kernel.KeyPromptBaseline: "stale baseline",
	}); err != nil {
		t.Fatal(err)
	}
	if err := m.AllowWake(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	env, err := s.GetSessionOverrideEnv(ctx, user, sid)
	if err != nil {
		t.Fatal(err)
	}
	if env[kernel.KeyPromptBaseline] != assistantBaseline {
		t.Fatalf("baseline=%q", env[kernel.KeyPromptBaseline])
	}
}

func TestSyncBaselineSkipsOrdinarySession(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "base-plain-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if err := m.SyncBaseline(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	env, err := s.GetSessionOverrideEnv(ctx, user, sid)
	if err != nil {
		t.Fatal(err)
	}
	if env[kernel.KeyPromptBaseline] != "" {
		t.Fatalf("ordinary session baseline=%q", env[kernel.KeyPromptBaseline])
	}
}

func TestDutyWritesSessionRules(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	m := NewModule()
	m.ctx = &app.AppContext{Store: s}
	ctx := context.Background()
	user := "duty-evt-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := s.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	sid := "sess-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	if err := m.Duty(ctx, user, "other-"+user, map[string]any{"text": "x"}); !errors.Is(err, errAssistantDuty) {
		t.Fatalf("other session err=%v", err)
	}
	if err := m.Duty(ctx, user, sid, map[string]any{"text": "  盯盘值班  "}); err != nil {
		t.Fatal(err)
	}
	if got := m.readDuty(ctx, user, sid); got != "盯盘值班" {
		t.Fatalf("duty=%q", got)
	}
	if err := m.Duty(ctx, user, sid, map[string]any{"text": "  "}); err == nil {
		t.Fatal("empty text should fail")
	}
	if got := m.readDuty(ctx, user, sid); got != "盯盘值班" {
		t.Fatalf("empty emit cleared duty: %q", got)
	}
	if err := m.Duty(ctx, user, sid, map[string]any{"duty": "  旧字段值班  "}); err != nil {
		t.Fatal(err)
	}
	if got := m.readDuty(ctx, user, sid); got != "旧字段值班" {
		t.Fatalf("duty key=%q", got)
	}
	workID := "work-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, workID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionBotID(ctx, user, workID, bot.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.Duty(ctx, user, workID, map[string]any{"text": "长任务改职责"}); err != nil {
		t.Fatal(err)
	}
	if got := m.readDuty(ctx, user, sid); got != "长任务改职责" {
		t.Fatalf("worker duty=%q", got)
	}
}
