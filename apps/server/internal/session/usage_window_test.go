package session

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"

	"autoai/agent/internal/common/store"
	"autoai/agent/internal/common/wsx"
	"autoai/agent/internal/testdb"
)

type usageFixture struct {
	store     *store.Store
	history   *store.SessionHistory
	user      string
	sessionID string
	seq       int
}

func newUsageFixture(t *testing.T) *usageFixture {
	t.Helper()
	st := store.NewFromDB(testdb.OpenDB(t))
	suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
	return &usageFixture{
		store:     st,
		history:   store.NewSessionHistory(st),
		user:      "usage-" + suffix,
		sessionID: "usage-" + suffix + "-s",
	}
}

func (f *usageFixture) push(t *testing.T, typ string, data map[string]any) {
	t.Helper()
	f.seq++
	env := wsx.Envelope{
		ProtocolVersion: wsx.ProtocolVersion,
		EventID:         fmt.Sprintf("%s-%d", f.sessionID, f.seq),
		SessionID:       f.sessionID,
		OwnerUserID:     f.user,
		RunID:           "main",
		Seq:             f.seq,
		Timestamp:       time.Date(2026, 3, 1, 0, 0, f.seq, 0, time.UTC),
		Kind:            "delta",
		Type:            typ,
		Data:            data,
	}
	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.PersistSessionEvent(context.Background(), env, string(raw)); err != nil {
		t.Fatal(err)
	}
}

func (f *usageFixture) assistantDelta(t *testing.T, inputTokens, outputTokens int) {
	f.push(t, "item.completed", map[string]any{
		"action": "message_added",
		"index":  f.seq,
		"message": map[string]any{
			"type": "assistant",
			"message": map[string]any{
				"role":    "assistant",
				"id":      fmt.Sprintf("resp-%d", f.seq),
				"model":   "claude",
				"content": []any{map[string]any{"type": "text", "text": "ok"}},
				"usage": map[string]any{
					"input_tokens": inputTokens, "output_tokens": outputTokens,
					"cache_read_input_tokens": 0, "cache_creation_input_tokens": 0,
				},
			},
		},
	})
}

func (f *usageFixture) turnTerminal(t *testing.T, totalTokens int) {
	f.push(t, "turn.terminal", map[string]any{
		"status": "succeeded",
		"sessionUsage": map[string]any{
			"totalTokens": totalTokens, "inputTokens": totalTokens / 2, "outputTokens": totalTokens / 2,
			"cacheReadTokens": 0, "cacheCreationTokens": 0, "activeDurationMs": 42,
		},
	})
}

// TestResolveSessionUsagePrefersTurnBoundary 回合边界带累计用量时直接采用，不再展开逐条 delta。
func TestResolveSessionUsagePrefersTurnBoundary(t *testing.T) {
	f := newUsageFixture(t)
	f.assistantDelta(t, 100, 50)
	f.turnTerminal(t, 9000)
	f.assistantDelta(t, 100, 50)

	usage, err := ResolveSessionUsage(context.Background(), f.history, f.user, f.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if got := asInt(usage["totalTokens"]); got != 9000 {
		t.Fatalf("totalTokens=%d want 9000 (turn boundary)", got)
	}
	if got := asInt(usage["activeDurationMs"]); got != 42 {
		t.Fatalf("activeDurationMs=%d want 42", got)
	}
}

// TestResolveSessionUsageSkipsFullScan 没有回合边界用量时返回空，不扫全量 delta。
func TestResolveSessionUsageSkipsFullScan(t *testing.T) {
	f := newUsageFixture(t)
	f.assistantDelta(t, 100, 50)
	f.assistantDelta(t, 200, 20)

	usage, err := ResolveSessionUsage(context.Background(), f.history, f.user, f.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if usage != nil {
		t.Fatalf("usage=%v want nil", usage)
	}
}
