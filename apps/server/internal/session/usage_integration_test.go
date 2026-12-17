package session

import (
	"context"
	"os"
	"testing"
)

// TestResolveSessionUsageIntegration 从 PostgreSQL 读回最近回合边界上的累计用量。
// 自己写入会话与回合边界，不依赖库里预先存在的演示数据。
func TestResolveSessionUsageIntegration(t *testing.T) {
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("DATABASE_URL is required for integration test")
	}
	f := newUsageFixture(t)
	f.assistantDelta(t, 120, 30)
	f.turnTerminal(t, 300)

	usage, err := ResolveSessionUsage(context.Background(), f.history, f.user, f.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if usage == nil {
		t.Fatal("expected usage map")
	}
	if asInt(usage["inputTokens"]) <= 0 && asInt(usage["outputTokens"]) <= 0 {
		t.Fatalf("expected non-zero usage, got %+v", usage)
	}
	if got := asInt(usage["totalTokens"]); got != 300 {
		t.Fatalf("totalTokens=%d want 300", got)
	}
}

func asInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case float64:
		return int(n)
	case int64:
		return int(n)
	default:
		return 0
	}
}
