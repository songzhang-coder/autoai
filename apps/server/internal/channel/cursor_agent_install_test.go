package channel

import (
	"context"
	"testing"

	"autoai/agent/internal/desktop/desktoptest"
)

func TestResolveCursorAgentBinUsesDesktop(t *testing.T) {
	desk := desktoptest.NewLocalDesktop("u", t.TempDir())
	got, err := resolveCursorAgentBin(context.Background(), desk)
	if err != nil || got != "cursor-agent" {
		t.Fatalf("got %q err=%v", got, err)
	}
	if _, err := resolveCursorAgentBin(context.Background(), nil); err == nil {
		t.Fatal("want error for nil desk")
	}
}
