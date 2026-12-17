package kernel

import (
	"context"
	"strings"
	"testing"

	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/testdb"
)

func TestIsPromptSectionKey(t *testing.T) {
	t.Parallel()
	for _, key := range PromptSectionKeys {
		if !IsPromptSectionKey(key) {
			t.Fatalf("%s should be a prompt section key", key)
		}
	}
	if IsPromptSectionKey("CWD") || IsPromptSectionKey("WS_GIT_REPO") {
		t.Fatal("non-prompt keys must not match")
	}
}

func TestApplyPromptSectionsDefaults(t *testing.T) {
	t.Parallel()
	got := ApplyPromptSections("BASE", "Session environment:\nCWD=/w", "# Environment\ncwd", "", "skills\n", "tools\n", nil)
	for _, want := range []string{"BASE", "# Session rules\nSession environment:\nCWD=/w", "# Environment\ncwd", "skills", "tools"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestApplyPromptSectionsStablePrefixBeforeVolatile(t *testing.T) {
	t.Parallel()
	got := ApplyPromptSections("BASE", "CWD=/w", "# Environment\nToday: 2099-01-01", "# Memory\nnote", "Available skills:\n- a\n", "", nil)
	iBase := strings.Index(got, "BASE")
	iSkills := strings.Index(got, "Available skills:")
	iRules := strings.Index(got, "# Session rules")
	iEnv := strings.Index(got, "# Environment")
	iMem := strings.Index(got, "# Memory")
	if iBase < 0 || iSkills < 0 || iRules < 0 || iEnv < 0 || iMem < 0 {
		t.Fatalf("missing sections:\n%s", got)
	}
	if !(iBase < iSkills && iSkills < iRules && iRules < iEnv && iEnv < iMem) {
		t.Fatalf("want baseline→skills→rules→env→memory order, idxs %d %d %d %d %d\n%s", iBase, iSkills, iRules, iEnv, iMem, got)
	}
}

func TestApplyPromptSectionsOverrides(t *testing.T) {
	t.Parallel()
	env := map[string]string{
		KeyPromptBaseline:     "CUSTOM_BASE",
		KeyPromptSessionRules: "Ship small diffs.",
		KeyPromptEnvironment:  "Prefer tabs.",
		KeyPromptSkillsNote:   "Load deploy first.",
		KeyPromptToolsNote:    "Prefer Read.",
	}
	got := ApplyPromptSections("BASE", "Session environment:\nCWD=/w", "# Environment\ncwd", "", "Available skills:\n- a\n", "Tools:\n- Read\n", env)
	trimmed := strings.TrimSpace(got)
	if !strings.HasPrefix(trimmed, "CUSTOM_BASE") {
		t.Fatalf("baseline not replaced:\n%s", got)
	}
	if strings.HasPrefix(trimmed, "BASE\n") || trimmed == "BASE" {
		t.Fatalf("default baseline still present:\n%s", got)
	}
	if !strings.Contains(got, "# Session rules\nShip small diffs.\n\nSession environment:\nCWD=/w") {
		t.Fatalf("session rules replace+append failed:\n%s", got)
	}
	if !strings.Contains(got, "# Environment\ncwd\nPrefer tabs.") {
		t.Fatalf("environment note missing:\n%s", got)
	}
	if !strings.Contains(got, "Available skills:\n- a\nLoad deploy first.") {
		t.Fatalf("skills note missing:\n%s", got)
	}
	if !strings.Contains(got, "Tools:\n- Read\nPrefer Read.") {
		t.Fatalf("tools note missing:\n%s", got)
	}
}

func TestMemorySectionHousekeeping(t *testing.T) {
	t.Parallel()
	got := MemorySection("/home/autoai/.autoai/bots/b1/MEMORY.md", "")
	if !strings.Contains(got, "## Notes") || !strings.Contains(got, "Read the Index each turn.") {
		t.Fatalf("housekeeping missing:\n%s", got)
	}
	if !strings.Contains(got, "On a work turn, append a short note for a new correction.") {
		t.Fatalf("work note missing:\n%s", got)
	}
	if strings.Contains(got, "dream turns") || strings.Contains(got, "ListSessions") || strings.Contains(got, "remote-control") {
		t.Fatalf("memory section still carries the dream agenda:\n%s", got)
	}
}

func TestApplyPromptSectionsMemory(t *testing.T) {
	t.Parallel()
	got := ApplyPromptSections("BASE", "", "# Environment\ncwd", MemorySection("/home/autoai/.autoai/bots/b1/MEMORY.md", ""), "skills\n", "tools\n", nil)
	if !strings.Contains(got, "## Notes\nPath: /home/autoai/.autoai/bots/b1/MEMORY.md") || !strings.Contains(got, "skills") {
		t.Fatalf("memory block:\n%s", got)
	}
}

func TestMemoryPath(t *testing.T) {
	t.Parallel()
	if MemoryRel("bot-1") != ".autoai/bots/bot-1/MEMORY.md" {
		t.Fatalf("rel=%q", MemoryRel("bot-1"))
	}
	if MemoryPath("/home/dev", "bot-1") != "/home/dev/.autoai/bots/bot-1/MEMORY.md" {
		t.Fatalf("path with root=%q", MemoryPath("/home/dev", "bot-1"))
	}
	if MemoryPath("", "bot-1") != ".autoai/bots/bot-1/MEMORY.md" {
		t.Fatalf("path without root=%q", MemoryPath("", "bot-1"))
	}
	if MemoryPath("/home/autoai", "../x") != "" || MemoryPath("", "") != "" {
		t.Fatal("invalid bot id must be empty")
	}
	if BotIDFromMemoryPath("/home/dev/.autoai/bots/b1/MEMORY.md") != "b1" {
		t.Fatalf("bot id from workspace path")
	}
	if BotIDFromMemoryPath(".autoai/bots/b1/MEMORY.md") != "b1" {
		t.Fatalf("bot id from rel path")
	}
}

func TestAssistantCWD(t *testing.T) {
	t.Parallel()
	if AssistantCWD("b1") != "bot-b1" {
		t.Fatalf("cwd=%q", AssistantCWD("b1"))
	}
	if AssistantCWD("") != "" || AssistantCWD("../x") != "" || AssistantCWD("a/b") != "" {
		t.Fatal("invalid bot id must be empty")
	}
}

func TestCursorPromptPrefix(t *testing.T) {
	t.Parallel()
	env := map[string]string{
		KeyPromptBaseline:     "You are this assistant.",
		KeyPromptSessionRules: "Be brief.",
		KeyPromptEnvironment:  "Use tabs.",
	}
	got := CursorPromptPrefix("Session environment:\nCWD=/w", env, "")
	if !strings.HasPrefix(got, "You are this assistant.\n\nBe brief.\n\nUse tabs.\n\nSession environment:\nCWD=/w") {
		t.Fatalf("cursor prefix:\n%s", got)
	}
	if strings.Contains(got, "# Memory") {
		t.Fatalf("empty memory must stay out:\n%s", got)
	}
	env[KeyMemory] = "/home/autoai/.autoai/bots/b1/MEMORY.md"
	got = CursorPromptPrefix("Session environment:\nCWD=/w", env, "prefer bun")
	if !strings.Contains(got, "## Notes\nPath: /home/autoai/.autoai/bots/b1/MEMORY.md") || !strings.Contains(got, "prefer bun") {
		t.Fatalf("cursor notes path missing:\n%s", got)
	}
	if !strings.Contains(got, "Read the Index each turn.") {
		t.Fatalf("memory notes incomplete:\n%s", got)
	}
	if strings.Contains(got, "## Actions") || strings.Contains(got, "DesktopAction") {
		t.Fatalf("actions layer must be gone:\n%s", got)
	}
}

func TestSessionEnvCarriesStoredPromptRules(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	user := "prompt-duty-" + t.Name()
	k := New(st, st, testTerminals, config.Model{})
	b := Bundle{User: user, Terminal: Terminal{ID: "t1", OS: "linux", Workspace: "/ws"}}
	env, err := k.SessionEnv(context.Background(), b, map[string]string{KeyPromptSessionRules: "值班处理告警"})
	if err != nil {
		t.Fatal(err)
	}
	if env[KeyPromptSessionRules] != "值班处理告警" {
		t.Fatalf("session env=%v", env)
	}
}

func TestSessionContextSkipsPromptSections(t *testing.T) {
	t.Parallel()
	spec := RuntimeSpec{Env: map[string]string{
		KeyCWD:                "/work",
		KeyPromptBaseline:     "long baseline text",
		KeyPromptSessionRules: "custom rules",
	}}
	got := spec.SessionContext()
	if !strings.Contains(got, "CWD=/work") {
		t.Fatalf("CWD missing:\n%s", got)
	}
	if strings.Contains(got, KeyPromptBaseline) || strings.Contains(got, "long baseline") ||
		strings.Contains(got, KeyPromptSessionRules) || strings.Contains(got, "custom rules") {
		t.Fatalf("prompt section leaked into SessionContext:\n%s", got)
	}
}
