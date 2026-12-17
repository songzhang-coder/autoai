package channel

import (
	"context"
	"strings"
	"testing"

	"autoai/agent/internal/common/config"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/runner"
)

func TestCompactCommandArgs(t *testing.T) {
	if _, ok := compactCommandArgs("继续岗位职责"); ok {
		t.Fatal("plain text")
	}
	args, ok := compactCommandArgs("/compact")
	if !ok || args != "" {
		t.Fatalf("bare compact args=%q ok=%v", args, ok)
	}
	args, ok = compactCommandArgs("/compact keep file names")
	if !ok || args != "keep file names" {
		t.Fatalf("custom args=%q ok=%v", args, ok)
	}
	args, ok = compactCommandArgs("<command-name>/compact</command-name>\n<command-args>keep</command-args>")
	if !ok || args != "keep" {
		t.Fatalf("xml args=%q ok=%v", args, ok)
	}
}

func TestTakeCompactNoteOnce(t *testing.T) {
	m := &Manager{}
	m.markCompactNote("s1", "  summary  ")
	if got := m.takeCompactNote("s1"); got != "summary" {
		t.Fatalf("first=%q", got)
	}
	if got := m.takeCompactNote("s1"); got != "" {
		t.Fatalf("second=%q", got)
	}
}

func TestResetACPContextUsageKeepsInflow(t *testing.T) {
	m := &Manager{
		acpSessionUsage: map[string]*acpSessionUsageState{
			"s1": {inputTokens: 900_000, outputTokens: 20_000, contextUsedTokens: 180_000, settledTokens: 800_000},
		},
	}
	m.resetACPContextUsage("s1")
	if got := m.acpContextUsed("s1"); got != 0 {
		t.Fatalf("used=%d", got)
	}
	st := m.acpSessionUsage["s1"]
	if st.inputTokens != 900_000 || st.outputTokens != 20_000 {
		t.Fatalf("inflow changed %+v", st)
	}
	if st.settledTokens != 920_000 {
		t.Fatalf("settled=%d", st.settledTokens)
	}
}

func TestSeedACPUsagePrefersStoredContextUsed(t *testing.T) {
	st := &acpSessionUsageState{}
	seedACPUsageStateLocked(st, map[string]any{
		"inputTokens":       3_000_000,
		"outputTokens":      100_000,
		"contextUsedTokens": 12_000,
	})
	if st.contextUsedTokens != 12_000 {
		t.Fatalf("used=%d", st.contextUsedTokens)
	}
	if st.settledTokens != 3_100_000 {
		t.Fatalf("settled=%d", st.settledTokens)
	}
}

func TestCompactCursorACPClearsMappingAndWritesNote(t *testing.T) {
	root := t.TempDir()
	sid := "bot-main"
	if err := runner.SaveCursorACPSessionID(root, sid, "acp-old", "/tmp", "", ""); err != nil {
		t.Fatal(err)
	}
	m := &Manager{
		config: config.Config{AgentsRoot: root},
		acpSessionUsage: map[string]*acpSessionUsageState{
			sid: {inputTokens: 200_000, outputTokens: 10_000, contextUsedTokens: 180_000, settledTokens: 210_000},
		},
		seq: map[string]int{sid: 3},
	}
	if err := m.compactCursorACP(context.Background(), sid, "u1", "", true, 180_000, kernel.BotCompactTokens, compactReasonWake); err != nil {
		t.Fatal(err)
	}
	if got := runner.LoadCursorACPSessionID(root, sid); got != "" {
		t.Fatalf("mapping still %q", got)
	}
	note := m.takeCompactNote(sid)
	if note != kernel.CompactFallbackNote() {
		t.Fatalf("note=%q", note)
	}
	if m.acpContextUsed(sid) != 0 {
		t.Fatalf("used=%d", m.acpContextUsed(sid))
	}
	if m.takeCompactNote(sid) != "" {
		t.Fatal("note should be one-shot")
	}
}

func TestCompactCursorACPManualUsesContinuation(t *testing.T) {
	root := t.TempDir()
	m := &Manager{config: config.Config{AgentsRoot: root}, seq: map[string]int{}}
	if err := m.compactCursorACP(context.Background(), "s1", "u1", "", false, 10, kernel.BotCompactTokens, compactReasonCommand); err != nil {
		t.Fatal(err)
	}
	note := m.takeCompactNote("s1")
	if !strings.Contains(note, kernel.CompactFallbackNote()) && !strings.Contains(note, "continued from a previous conversation") {
		t.Fatalf("note=%q", note)
	}
}
