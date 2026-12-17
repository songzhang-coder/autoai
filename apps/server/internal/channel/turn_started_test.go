package channel

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"autoai/agent/internal/agentloop/plugins/plugintest"
	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/testdb"
)

// turnPlugin 写一个插件包：动作 sync，ui.json 的 on 由参数给出。
func turnPlugin(t *testing.T, name, on string) kernel.Plugin {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	plugintest.Write(t, dir, map[string]string{
		".codex-plugin/plugin.json": `{"name":"` + name + `","version":"1.0.0","autoai":{"apiVersion":"3","runtime":{"actions":{"sync":{"command":{"default":["true"]}}}}}}`,
		"ui.json":                   `{"apiVersion":"3","on":[` + on + `]}`,
	})
	pkg := plugintest.Load(t, dir)
	return kernel.Plugin{Package: pkg}
}

// TestRunTurnStarted 订阅 turn.started 的动作按顺序执行，返回执行后的会话级存储；失败时本轮不开始。
func TestRunTurnStarted(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user, sessionID := "turn-started-user", "sess-turn-started"
	if err := st.EnsureSessionOverrideEnv(ctx, user, sessionID); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, config.Config{})
	b := kernel.Bundle{User: user, Plugins: []kernel.Plugin{
		turnPlugin(t, "late", `{"event":"turn.started","action":"sync","order":20}`),
		turnPlugin(t, "early", `{"event":"turn.started","action":"sync","order":10}`),
		turnPlugin(t, "other", `{"event":"file.open","action":"sync"}`),
	}}

	var mu sync.Mutex
	var calls []string
	m.SetPluginActionRunner(func(ctx context.Context, u, sid string, call tools.PluginActionCall) (map[string]any, error) {
		mu.Lock()
		calls = append(calls, call.Plugin+"/"+call.Action)
		mu.Unlock()
		if u != user || sid != sessionID || len(call.Input) != 0 {
			t.Fatalf("user=%q session=%q input=%v", u, sid, call.Input)
		}
		return nil, st.UpsertSessionOverrideEnv(ctx, user, sessionID, map[string]string{"LLM_MODEL": "m-" + call.Plugin})
	})
	got, err := m.runTurnStarted(ctx, user, sessionID, b, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("calls=%v", calls)
	}
	seen := map[string]bool{}
	for _, c := range calls {
		seen[c] = true
	}
	if !seen["early/sync"] || !seen["late/sync"] {
		t.Fatalf("calls=%v", calls)
	}
	if got["LLM_MODEL"] != "m-early" && got["LLM_MODEL"] != "m-late" {
		t.Fatalf("stored after subscribers=%v", got)
	}

	m.SetPluginActionRunner(func(context.Context, string, string, tools.PluginActionCall) (map[string]any, error) {
		return nil, errors.New("provider missing")
	})
	if _, err := m.runTurnStarted(ctx, user, sessionID, b, got); err == nil {
		t.Fatal("subscriber failure must stop the turn")
	}

	quiet := kernel.Bundle{User: user, Plugins: []kernel.Plugin{b.Plugins[2]}}
	stored := map[string]string{"K": "v"}
	if got, err := m.runTurnStarted(ctx, user, sessionID, quiet, stored); err != nil || got["K"] != "v" {
		t.Fatalf("no subscribers: got=%v err=%v", got, err)
	}
}

func TestDeliverSubscribersTurnEndedContinuesOnFailure(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user, sessionID := "turn-ended-user", "sess-turn-ended"
	m := NewManager(st, config.Config{})
	var calls []string
	m.SetPluginActionRunner(func(_ context.Context, u, sid string, call tools.PluginActionCall) (map[string]any, error) {
		calls = append(calls, call.Plugin)
		if u != user || sid != sessionID || call.Input["channel"] != "scheduled" {
			t.Fatalf("user=%q session=%q input=%v", u, sid, call.Input)
		}
		if call.Plugin == "boom" {
			return nil, errors.New("wake write failed")
		}
		return map[string]any{}, nil
	})
	b := kernel.Bundle{User: user, Plugins: []kernel.Plugin{
		turnPlugin(t, "alpha", `{"event":"turn.ended","action":"sync","order":10}`),
		turnPlugin(t, "boom", `{"event":"turn.ended","action":"sync","order":20}`),
	}}
	payload := map[string]any{"channel": "scheduled"}
	if err := m.deliverSubscribers(ctx, user, sessionID, kernel.EventTurnEnded, b, payload, false); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || calls[0] != "alpha" || calls[1] != "boom" {
		t.Fatalf("calls=%v", calls)
	}
	if err := m.deliverSubscribers(ctx, user, sessionID, kernel.EventTurnEnded, b, payload, true); err == nil {
		t.Fatal("failTurn should return the subscriber error")
	}
}
