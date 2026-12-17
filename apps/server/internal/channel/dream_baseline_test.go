package channel

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/bots"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/testdb"
)

func TestStampDreamBaseline(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "dream-base"
	sid := "dream-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	m := NewManager(st, config.Config{})
	if err := m.stampDreamBaseline(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	env, err := st.GetSessionOverrideEnv(ctx, user, sid)
	if err != nil {
		t.Fatal(err)
	}
	if env[kernel.KeyPromptBaseline] != bots.DreamBaseline {
		t.Fatalf("baseline=%q", env[kernel.KeyPromptBaseline])
	}
	if strings.Contains(bots.DreamBaseline, "coding agent") || strings.Contains(bots.DreamBaseline, "ListSessions") {
		t.Fatalf("baseline carries the coding prompt or the plugin agenda: %q", bots.DreamBaseline)
	}
}
