package channel

import (
	"context"
	"testing"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/config"
)

func TestWakeRouteFromPayload(t *testing.T) {
	target, workerID, beat := wakeRouteFromPayload([]byte(`{"type":"wake","sessionId":"main","text":"整理","wakeTarget":"worker","workerId":"w-1","beat":"dream"}`))
	if target != "worker" || workerID != "w-1" || beat != "dream" {
		t.Fatalf("got %q %q %q", target, workerID, beat)
	}
	target, workerID, beat = wakeRouteFromPayload([]byte(`{"type":"append","sessionId":"main","text":"hi"}`))
	if target != "" || workerID != "" || beat != "" {
		t.Fatalf("legacy got %q %q %q", target, workerID, beat)
	}
}

func TestPluginWakeTargetsLongTask(t *testing.T) {
	m := NewManager(nil, config.Config{})
	life := &recordingLife{}
	m.SetAssistantLife(life)
	m.sessions["main"] = app.SessionAttachResult{SessionID: "main", UserID: "u1"}
	m.sessions["w-dream"] = app.SessionAttachResult{SessionID: "w-dream", UserID: "u1"}

	got, err := m.pluginTurnTarget(context.Background(), "u1", "main", []byte(`{"type":"wake","sessionId":"main","text":"整理","wakeTarget":"worker","workerId":"w-dream","beat":"dream"}`), true)
	if err != nil {
		t.Fatal(err)
	}
	if !got.worker || got.sessionID != "w-dream" || got.beat != "dream" {
		t.Fatalf("target=%+v", got)
	}
	if len(life.longTasks) != 1 || life.longTasks[0] != "main->w-dream" {
		t.Fatalf("ensured=%v", life.longTasks)
	}

	legacy, err := m.pluginTurnTarget(context.Background(), "u1", "main", []byte(`{"type":"append","sessionId":"main","text":"入站"}`), true)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.worker || legacy.sessionID != "main" {
		t.Fatalf("legacy=%+v", legacy)
	}
	if len(life.longTasks) != 1 {
		t.Fatalf("legacy must not create a task: %v", life.longTasks)
	}
}

func TestPluginWakeRequiresWorkerID(t *testing.T) {
	m := NewManager(nil, config.Config{})
	m.SetAssistantLife(&recordingLife{})
	_, err := m.pluginTurnTarget(context.Background(), "u1", "main", []byte(`{"type":"wake","wakeTarget":"worker","text":"整理"}`), true)
	if err == nil {
		t.Fatal("missing workerId")
	}
}
