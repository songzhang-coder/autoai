package session

import (
	"context"
	"os"
	"testing"

	"autoai/agent/internal/common/store"
	"autoai/agent/internal/testdb"
)

func TestResolveSessionUsageIntegration(t *testing.T) {
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("DATABASE_URL is required for integration test")
	}
	st := store.NewFromDB(testdb.OpenDB(t))

	history := store.NewSessionHistory(st)
	usage, err := ResolveSessionUsage(
		context.Background(),
		history,
		"demo-agent",
		"cb2dff38-0e0b-4b0a-9f0a-30b302921a6e",
	)
	if err != nil {
		t.Fatal(err)
	}
	if usage == nil {
		t.Fatal("expected usage map")
	}
	if asInt(usage["inputTokens"]) <= 0 && asInt(usage["outputTokens"]) <= 0 {
		t.Fatalf("expected non-zero usage, got %+v", usage)
	}
}

func asInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case float64:
		return int(n)
	default:
		return 0
	}
}
