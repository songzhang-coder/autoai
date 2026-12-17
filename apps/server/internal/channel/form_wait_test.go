package channel

import (
	"context"
	"testing"
	"time"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/testdb"
)

// 回合在跑到 turn.ended 之前就失败（附着、turn.started 插件、设备离线等），也要给父助手写失败回报。
func TestRunPromptItemReportsFailedTaskToBot(t *testing.T) {
	sid, user := "sess-fail-report", "u-fail-report"
	m := NewManager(store.NewFromDB(testdb.OpenDB(t)), config.Config{})
	life := &recordingLife{}
	m.SetAssistantLife(life)
	// 重试预算已用完：这次失败是最终失败，不再自动续跑。
	m.resumeAttempts[sid] = maxResumeAttempts
	if !m.tryBeginPromptJob(sid, "run-fail") {
		t.Fatal("latch busy")
	}
	m.runPromptItem(context.Background(), "run-fail", user, "scheduled", sid, "任务", map[string]any{"beat": "wake"})
	got := life.reported()
	if len(got) != 1 || got[0].sessionID != sid || got[0].kind != kernel.TaskReportFailed {
		t.Fatalf("taskReports=%+v", got)
	}
}

func TestSessionSleepEndsCursorTurn(t *testing.T) {
	t.Parallel()
	cancelled := make(chan struct{})
	life := &recordingLife{}
	m := &Manager{
		life:          life,
		sessions:      map[string]app.SessionAttachResult{"s1": {UserID: "u1"}},
		promptCancels: map[string]context.CancelFunc{"s1": func() { close(cancelled) }},
	}
	m.mu.Lock()
	m.activePromptJobs = map[string]string{"s1": "run-1"}
	m.mu.Unlock()

	res, err := m.EmitEvent(context.Background(), "s1", app.EventRequest{
		Event:   kernel.EventSessionSleep,
		Payload: map[string]any{"seconds": 300.0, "text": "巡检IM"},
	})
	if err != nil || res.Delivered != 1 {
		t.Fatalf("sleep emit=%+v err=%v", res, err)
	}
	if life.stageSleep != 1 {
		t.Fatalf("active turn should stage sleep, got stage=%d", life.stageSleep)
	}
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("session.sleep should cancel the active prompt")
	}
	if !m.takeAskEndedTurn("s1") {
		t.Fatal("turn should be marked as ended by session.sleep")
	}
}
