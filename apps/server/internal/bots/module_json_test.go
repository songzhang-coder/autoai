package bots

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
)

func TestValidateBotAvatar(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"empty ok", "   ", ""},
		{"data image ok", "data:image/png;base64,AAAA", ""},
		{"not data url", "https://example.com/a.png", "avatar must be a data:image URL"},
		{"wrong mime", "data:text/plain;base64,AAAA", "avatar must be a data:image URL"},
		{"too large", "data:image/png;base64," + strings.Repeat("A", botAvatarMaxLen), "avatar too large"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := validateBotAvatar(c.in)
			if c.want == "" {
				if err != nil {
					t.Fatalf("unexpected err: %v", err)
				}
				return
			}
			if err == nil || err.Error() != c.want {
				t.Fatalf("got err=%v want=%q", err, c.want)
			}
		})
	}
}

func TestFirstNonEmpty(t *testing.T) {
	if got := firstNonEmpty("", "   ", "  x  ", "y"); got != "x" {
		t.Fatalf("got=%q", got)
	}
	if got := firstNonEmpty("", "  "); got != "" {
		t.Fatalf("got=%q", got)
	}
	if got := firstNonEmpty(); got != "" {
		t.Fatalf("got=%q", got)
	}
}

func TestStatusOfBot(t *testing.T) {
	rec := httptest.NewRecorder()
	statusOfBot(rec, sql.ErrNoRows)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("ErrNoRows code=%d", rec.Code)
	}
	rec = httptest.NewRecorder()
	statusOfBot(rec, errors.New("boom"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("other code=%d", rec.Code)
	}
}

func TestWorkTasksJSON(t *testing.T) {
	m := &Module{}
	rows := []store.SessionSummaryRecord{
		{SessionID: "main-1", Title: "主会话", Status: "active", CreatedAt: "t0", UpdatedAt: "t1"},
		{SessionID: "w-1", Title: "  ", FirstPrompt: " 修一下构建 ", Status: "done", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:05:00Z"},
		{SessionID: "w-2", Title: " 已命名 ", Status: "active", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:02:00Z"},
	}
	stats := map[string]store.SessionWorkStats{
		"w-1": {Paths: []string{"a.go", "b.go"}, Additions: 7, Deletions: 2, TotalTokens: 123, ActiveDurationMs: 456},
	}
	got := m.workTasksJSON(rows, " main-1 ", stats)
	if len(got) != 2 {
		t.Fatalf("len=%d got=%v", len(got), got)
	}
	first := got[0]
	if first["sessionId"] != "w-1" || first["title"] != "修一下构建" {
		t.Fatalf("first=%v", first)
	}
	if first["running"] != false || first["startedAt"] != "2026-01-01T00:00:00Z" || first["endedAt"] != "2026-01-01T00:05:00Z" {
		t.Fatalf("time fields=%v", first)
	}
	if first["additions"] != 7 || first["deletions"] != 2 || first["totalTokens"] != 123 || first["changedFiles"] != 2 || first["durationMs"] != 456 {
		t.Fatalf("stats fields=%v", first)
	}
	second := got[1]
	if second["title"] != "已命名" {
		t.Fatalf("second=%v", second)
	}
	if second["running"] != false || second["endedAt"] != "2026-01-01T00:02:00Z" {
		t.Fatalf("non-running task should close with updatedAt: %v", second)
	}
}

func TestBotJSONTasksDefaults(t *testing.T) {
	m := &Module{}
	b := store.Bot{
		ID:          "bot-1",
		OwnerUserID: "local",
		Title:       "助手",
		SessionID:   "main-1",
		Status:      "active",
	}
	env := map[string]string{
		kernel.KeyTerminal:               " docker ",
		kernel.KeyTerminalLabel:          " 本地 ",
		kernel.KeyPromptSessionRules:     " 回答一句话 ",
		kernel.KeyModelProviderID:        " p1 ",
		kernel.KeySubtaskModelProviderID: "a, ,\nb",
	}
	got := m.botJSONTasks(context.Background(), b, env, nil)
	if got["id"] != "bot-1" || got["title"] != "助手" || got["sessionId"] != "main-1" {
		t.Fatalf("basic=%v", got)
	}
	if got["duty"] != "回答一句话" || got["modelProviderId"] != "p1" {
		t.Fatalf("env mapped=%v", got)
	}
	if got["workspaceDevice"] != "" || got["workspaceDeviceLabel"] != "本地" {
		t.Fatalf("workspace=%v/%v", got["workspaceDevice"], got["workspaceDeviceLabel"])
	}
	if tasks, ok := got["tasks"].([]map[string]any); !ok || len(tasks) != 0 {
		t.Fatalf("tasks=%v", got["tasks"])
	}
	// nil ctx 时 provider 列表不可得：未知的 provider ID 会被过滤掉，结果为空切片。
	subs, ok := got["subtaskModelProviderIds"].([]string)
	if !ok || len(subs) != 0 {
		t.Fatalf("subtask ids=%v", got["subtaskModelProviderIds"])
	}
	slots, ok := got["channelSlots"].([]string)
	if !ok || len(slots) != 0 {
		t.Fatalf("channelSlots=%v", got["channelSlots"])
	}
	wake, ok := got["wakeSlots"].([]string)
	if !ok || len(wake) != 0 {
		t.Fatalf("wakeSlots=%v", got["wakeSlots"])
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatalf("marshal: %v", err)
	}

	nilGot := m.botJSONTasks(context.Background(), b, nil, nil)
	if tasks, ok := nilGot["tasks"].([]map[string]any); !ok || len(tasks) != 0 {
		t.Fatalf("nil env tasks=%v", nilGot["tasks"])
	}
	if nilGot["workspaceDevice"] != "" || nilGot["workspaceDeviceLabel"] != "" {
		t.Fatalf("nil env workspace=%v", nilGot)
	}
}

func TestStoredWorkStatsNilSafe(t *testing.T) {
	var nilModule *Module
	if got := nilModule.storedWorkStats(context.Background(), "local", []string{"s1"}); len(got) != 0 {
		t.Fatalf("nil module got=%v", got)
	}
	m := &Module{}
	if got := m.storedWorkStats(context.Background(), "local", nil); len(got) != 0 {
		t.Fatalf("empty ids got=%v", got)
	}
}
