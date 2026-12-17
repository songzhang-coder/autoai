package agentloop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/common/wsx"
	"autoai/agent/internal/runner"
)

// eventLog 按 channel 口径把出站事件转成落库记录（进度类只推不落库）。
type eventLog struct {
	seq     int
	records []store.SessionEventRecord
}

func (l *eventLog) sink(t *testing.T) Sink {
	return func(ev Event) error {
		switch ev.Type {
		case "turn.progress", "tool.progress":
			return nil
		}
		l.seq++
		env := wsx.Envelope{
			ProtocolVersion: wsx.ProtocolVersion,
			EventID:         fmt.Sprintf("e%d", l.seq),
			SessionID:       "s-cold",
			TurnID:          ev.TurnID,
			RunID:           ev.RunID,
			Seq:             l.seq,
			Timestamp:       time.Unix(int64(l.seq), 0).UTC(),
			Kind:            ev.Kind,
			Type:            ev.Type,
			Data:            ev.Data,
		}
		raw, err := json.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}
		l.records = append(l.records, store.SessionEventRecord{ID: env.EventID, SessionID: env.SessionID, EventType: env.Type, PayloadJSON: string(raw)})
		return nil
	}
}

func requestMessagesKey(t *testing.T, req llm.StreamRequest) string {
	t.Helper()
	raw, err := json.Marshal(req.Messages)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// mainRequests 去掉摘要请求：暖会话保留上次输入 token 数会多一次自动压缩尝试，冷启动从 0 估算。
func mainRequests(reqs []llm.StreamRequest) []llm.StreamRequest {
	out := reqs[:0]
	for _, r := range reqs {
		if !isCompactRequest(r) {
			out = append(out, r)
		}
	}
	return out
}

// TestColdStartMatchesWarmContext 改写上下文的操作之后，按落库记录冷启动的会话与暖会话发给模型的上下文一致，
// 下一条记录的下标也一致。
func TestColdStartMatchesWarmContext(t *testing.T) {
	bigRead := func(i int) toolUse {
		return toolUse{fmt.Sprintf("r%d", i), "Read", map[string]any{"file_path": fmt.Sprintf("big%d.txt", i)}}
	}
	many := make([]toolUse, 0, 12)
	for i := 0; i < 12; i++ {
		many = append(many, bigRead(i))
	}
	cases := []struct {
		name         string
		env          map[string]string
		compactSteps []scriptStep
		turns        []goldenTurn
	}{
		{name: "clear", turns: []goldenTurn{
			{text: "remember x", steps: []scriptStep{textStep("ok")}},
			{text: "/clear"},
		}},
		{name: "compact", turns: []goldenTurn{
			{text: "read a", steps: []scriptStep{toolStep("", toolUse{"tu1", "Read", map[string]any{"file_path": "a.txt"}}), textStep("alpha")}},
			{text: "/compact", steps: []scriptStep{textStep("compacted ack")}},
		}},
		{name: "max_tokens", turns: []goldenTurn{
			{text: "long", steps: []scriptStep{
				{events: []llm.StreamEvent{{Kind: "text_delta", Text: "partial"}, {Kind: "stop", StopReason: "max_tokens"}}},
				textStep(" continued"),
			}},
		}},
		{name: "ptl_recover", turns: []goldenTurn{
			{text: "first", steps: []scriptStep{textStep("one")}},
			{text: "second", steps: []scriptStep{errStep(llm.ErrPromptTooLong), textStep("after compact")}},
		}},
		{name: "microcompact_then_compact_fails", env: map[string]string{"AGENTLOOP_CONTEXT_WINDOW": "40000"},
			compactSteps: []scriptStep{errStep(errors.New("summary down")), errStep(errors.New("summary down"))},
			turns: []goldenTurn{{text: "read many", steps: []scriptStep{
				withUsage(toolStep("", many...), 8000),
				textStep("read them"),
			}}}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			isolateSkillEnv(t)
			t.Setenv("HOME", t.TempDir())
			ws := t.TempDir()
			if err := os.WriteFile(filepath.Join(ws, "a.txt"), []byte("alpha\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 12; i++ {
				if err := os.WriteFile(filepath.Join(ws, fmt.Sprintf("big%d.txt", i)), []byte(strings.Repeat("0123456789abcdefghij\n", 50)), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			snapshot := func() runner.RuntimeConfigSnapshot {
				snap := envSnapshot(map[string]string{"CWD": ws, "WS_GIT_WORKTREE": ws})
				for k, v := range tc.env {
					snap.Spec.Env[k] = v
				}
				return snap
			}
			final := goldenTurn{text: "next", steps: []scriptStep{textStep("fine")}}

			warmStreamer := &scriptStreamer{compactSteps: tc.compactSteps}
			for _, turn := range tc.turns {
				warmStreamer.steps = append(warmStreamer.steps, turn.steps...)
			}
			warmStreamer.steps = append(warmStreamer.steps, final.steps...)
			warm, err := Open(context.Background(), OpenOptions{SessionID: "s-cold", CWD: ws, Desktop: localDesk(ws), Snapshot: snapshot(), Streamer: warmStreamer})
			if err != nil {
				t.Fatal(err)
			}
			defer warm.Close()
			log := &eventLog{}
			for _, turn := range tc.turns {
				_ = warm.RunTurn(context.Background(), turn.text, log.sink(t))
			}
			if tc.name == "microcompact_then_compact_fails" && !strings.Contains(toKey(warm.messages), clearedToolResultMsg) {
				t.Fatal("setup: microcompact did not clear any tool result")
			}

			rc, err := store.RebuildRuntimeContext(log.records)
			if err != nil {
				t.Fatal(err)
			}
			if rc.NextIndex != warm.nextIndex {
				t.Fatalf("NextIndex=%d warm nextIndex=%d", rc.NextIndex, warm.nextIndex)
			}
			coldSnap := snapshot()
			coldSnap.Messages = rc.Messages
			coldSnap.NextIndex = rc.NextIndex
			coldStreamer := &scriptStreamer{steps: final.steps}
			cold, err := Open(context.Background(), OpenOptions{SessionID: "s-cold", CWD: ws, Desktop: localDesk(ws), Snapshot: coldSnap, Streamer: coldStreamer})
			if err != nil {
				t.Fatal(err)
			}
			defer cold.Close()

			warmStreamer.takeRequests()
			var warmIdx, coldIdx []any
			indexOf := func(dst *[]any) Sink {
				return func(ev Event) error {
					if ev.Type == "item.started" || ev.Type == "item.completed" || ev.Type == "item.delta" {
						*dst = append(*dst, ev.Data["index"])
					}
					return nil
				}
			}
			if err := warm.RunTurn(context.Background(), final.text, indexOf(&warmIdx)); err != nil {
				t.Fatal(err)
			}
			if err := cold.RunTurn(context.Background(), final.text, indexOf(&coldIdx)); err != nil {
				t.Fatal(err)
			}
			warmReqs, coldReqs := mainRequests(warmStreamer.takeRequests()), mainRequests(coldStreamer.takeRequests())
			if len(warmReqs) != 1 || len(coldReqs) != 1 {
				t.Fatalf("requests warm=%d cold=%d", len(warmReqs), len(coldReqs))
			}
			if w, c := requestMessagesKey(t, warmReqs[0]), requestMessagesKey(t, coldReqs[0]); w != c {
				t.Fatalf("cold context differs from warm\nwarm: %s\ncold: %s", w, c)
			}
			if fmt.Sprint(warmIdx) != fmt.Sprint(coldIdx) {
				t.Fatalf("indexes warm=%v cold=%v", warmIdx, coldIdx)
			}
		})
	}
}

// TestRebuildRuntimeContextGapNextIndex 历史有下标缺口时，NextIndex 取真实槽位数，冷启动新消息不会插进已有槽位。
func TestRebuildRuntimeContextGapNextIndex(t *testing.T) {
	log := &eventLog{}
	sink := log.sink(t)
	msg := func(text string) map[string]any { return newUserTextMessage(text).envelopeMap() }
	_ = sink(Event{Type: "item.completed", Kind: "delta", RunID: "main", Data: map[string]any{"itemId": "a", "index": 0, "itemKind": "user", "message": msg("a")}})
	_ = sink(Event{Type: "item.completed", Kind: "delta", RunID: "main", Data: map[string]any{"itemId": "d", "index": 3, "itemKind": "user", "message": msg("d")}})
	rc, err := store.RebuildRuntimeContext(log.records)
	if err != nil {
		t.Fatal(err)
	}
	if rc.NextIndex != 4 || len(rc.Messages) != 2 {
		t.Fatalf("rc=%+v", rc)
	}
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-gap",
		CWD:       t.TempDir(),
		Snapshot:  runner.RuntimeConfigSnapshot{Messages: rc.Messages, NextIndex: rc.NextIndex},
		Streamer:  &fakeStreamer{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var first any
	_ = s.RunTurn(context.Background(), "e", func(ev Event) error {
		if (ev.Type == "item.started" || ev.Type == "item.completed") && first == nil {
			first = ev.Data["index"]
		}
		return nil
	})
	if first != 4 {
		t.Fatalf("first new index=%v want 4", first)
	}
}
