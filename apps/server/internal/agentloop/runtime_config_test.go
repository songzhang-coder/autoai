package agentloop

import (
	"context"
	"sync"
	"testing"

	"autoai/agent/internal/runner"
)

// TestHostToolContextConcurrentWithConfigReload Host 动作读配置与 ApplyRuntimeSnapshot 并发：
// 各自拿到的是完整快照，已发出的上下文不随后续替换改变。
func TestHostToolContextConcurrentWithConfigReload(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-cfg-race",
		CWD:       dir,
		Snapshot:  runner.RuntimeConfigSnapshot{},
		Streamer:  &fakeStreamer{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	before := s.HostToolContext()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			snap := envSnapshot(map[string]string{
				"WS_PERMISSION_MODE": "default",
				"CWD":                dir,
				"TICK":               string(rune('a' + (i % 26))),
			})
			_ = s.ApplyRuntimeSnapshot(context.Background(), snap)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			_ = s.HostToolContext()
			_ = s.RuntimeView()
		}
	}()
	wg.Wait()

	if before.Env == nil {
		return
	}
	if _, ok := before.Env["TICK"]; ok {
		t.Fatal("published context mutated by later reload")
	}
}
