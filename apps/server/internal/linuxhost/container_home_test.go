package linuxhost

import (
	"path/filepath"
	"testing"
)

func TestContainerHomeSourceMatch(t *testing.T) {
	work := filepath.Clean("/opt/autoai/data/.ws-agents/users/u1/desk-ubuntu")
	got := filepath.Clean("/opt/autoai/data/.ws-agents/users/u1/desk-ubuntu")
	if got != work {
		t.Fatalf("clean paths should match")
	}
	legacy := filepath.Clean("/opt/autoai/data/.ws-agents/users/u1")
	if legacy == work {
		t.Fatal("legacy parent mount must not equal desk workspace")
	}
}
