package channel

import (
	"path/filepath"
	"testing"

	"autoai/agent/internal/common/config"
)

func TestOperWorkspaceDir_UserHome(t *testing.T) {
	m := &Manager{config: config.Config{AgentsRoot: "/data/.ws-agents"}}
	got, err := m.operWorkspaceDir("alice")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join("/data/.ws-agents", "users", "alice")
	if got != want {
		t.Fatalf("operWorkspaceDir=%q want %q", got, want)
	}
}
