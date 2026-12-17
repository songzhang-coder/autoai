package channel

import (
	"context"
	"fmt"
	"testing"
	"time"

	"autoai/agent/internal/kernel"
)

func TestACPMaxTurnsCancelsOverflowWave(t *testing.T) {
	cancelled := false
	m := &Manager{
		turnStreams: map[string]*turnStreamState{},
		promptCancels: map[string]context.CancelFunc{
			"s1": func() { cancelled = true },
		},
	}
	m.beginACPPrompt("s1", nil)
	for i := 0; i < kernel.MaxPromptTurns; i++ {
		id := fmt.Sprintf("t%d", i)
		m.markACPToolStarted("s1", id, "Shell")
		m.finishACPTool("s1", id)
	}
	if cancelled {
		t.Fatal("must not cancel within MaxPromptTurns")
	}
	m.markACPToolStarted("s1", "overflow", "Shell")
	if !cancelled {
		t.Fatal("expected cancelActivePrompt on overflow wave")
	}
	if !m.takeCompactContinueHit("s1") {
		t.Fatal("expected CompactContinueHit")
	}
	if m.takeMaxTurnsHit("s1") {
		t.Fatal("MaxTurnsHit must stay clear; overflow compact-continues")
	}
}

func TestACPToolElapsedSecondsFromActiveClock(t *testing.T) {
	m := &Manager{
		turnStreams: map[string]*turnStreamState{},
	}
	m.markACPToolStarted("s1", "tool-1", "Shell")
	m.mu.Lock()
	m.turnStreams["s1"].ActiveTools["tool-1"].startedAt = time.Now().Add(-3 * time.Second)
	m.mu.Unlock()

	if got := m.acpToolElapsedSeconds("s1", "tool-1"); got < 3 {
		t.Fatalf("elapsed=%d want >= 3", got)
	}
	elapsedMs := m.finishACPTool("s1", "tool-1")
	if elapsedMs < 3000 {
		t.Fatalf("finish elapsedMs=%d want >= 3000", elapsedMs)
	}
	if got := m.acpToolElapsedSeconds("s1", "tool-1"); got != 0 {
		t.Fatalf("after finish elapsed=%d", got)
	}
}

func TestACPConversationCategoriesShape(t *testing.T) {
	cats := acpConversationCategories(42)
	if len(cats) != 1 {
		t.Fatalf("len=%d", len(cats))
	}
	row, _ := cats[0].(map[string]any)
	if row["name"] != "Conversation" || row["tokens"] != 42 {
		t.Fatalf("row=%v", row)
	}
	if color, _ := row["color"].(string); color == "" {
		t.Fatal("missing color")
	}
}

func TestAcpContextUsagePayloadIncludesCategories(t *testing.T) {
	m := &Manager{
		acpSessionUsage: map[string]*acpSessionUsageState{
			"s1": {contextUsedTokens: 20},
		},
	}
	usage := m.acpContextUsagePayload("s1")
	if usage == nil {
		t.Fatal("nil payload")
	}
	if got, _ := usage["totalTokens"].(int); got != 20 {
		t.Fatalf("totalTokens=%v want 20", usage["totalTokens"])
	}
	if got, _ := usage["rawMaxTokens"].(int); got != kernel.BotCompactTokens {
		t.Fatalf("rawMaxTokens=%v want %d", usage["rawMaxTokens"], kernel.BotCompactTokens)
	}
	cats, ok := usage["categories"].([]any)
	if !ok || len(cats) != 1 {
		t.Fatalf("categories=%T %v", usage["categories"], usage["categories"])
	}
}

// TestAcpContextUsagePayloadUsesOccupancyNotInflow 圆环读占用，不读累计流入；上限为本尊压缩门闩。
func TestAcpContextUsagePayloadUsesOccupancyNotInflow(t *testing.T) {
	m := &Manager{
		acpSessionUsage: map[string]*acpSessionUsageState{
			"s1": {inputTokens: 3_500_000, outputTokens: 200_000, contextUsedTokens: 75_000},
		},
	}
	usage := m.acpContextUsagePayload("s1")
	if usage == nil {
		t.Fatal("nil payload")
	}
	if got, _ := usage["totalTokens"].(int); got != 75_000 {
		t.Fatalf("totalTokens=%v want 75,000（用占用而非累计）", usage["totalTokens"])
	}
	if got, _ := usage["rawMaxTokens"].(int); got != kernel.BotCompactTokens {
		t.Fatalf("rawMaxTokens=%v want %d", usage["rawMaxTokens"], kernel.BotCompactTokens)
	}
	pct, _ := usage["percentage"].(float64)
	if pct != 50 {
		t.Fatalf("percentage=%v want 50", pct)
	}
}

// TestSeedACPUsageWithoutOccupancyStartsAtZero 无落库占用时从 0 起，不把累计流入折成假占用。
func TestSeedACPUsageWithoutOccupancyStartsAtZero(t *testing.T) {
	st := &acpSessionUsageState{}
	seedACPUsageStateLocked(st, map[string]any{
		"inputTokens":  900_000,
		"outputTokens": 50_000,
	})
	if st.contextUsedTokens != 0 {
		t.Fatalf("used=%d want 0", st.contextUsedTokens)
	}
	if st.settledTokens != 950_000 {
		t.Fatalf("settled=%d", st.settledTokens)
	}
}

// TestSettleACPContextUsageOnlyAccumulates 结算只累加占用，不在阈值处假回落。
func TestSettleACPContextUsageOnlyAccumulates(t *testing.T) {
	st := &acpSessionUsageState{}
	st.inputTokens = kernel.BotCompactTokens - 1_000
	settleACPContextUsageLocked(st)
	if st.contextUsedTokens != kernel.BotCompactTokens-1_000 {
		t.Fatalf("used=%d", st.contextUsedTokens)
	}

	st.inputTokens += 5_000
	settleACPContextUsageLocked(st)
	if st.contextUsedTokens != kernel.BotCompactTokens+4_000 {
		t.Fatalf("after grow used=%d want %d", st.contextUsedTokens, kernel.BotCompactTokens+4_000)
	}
	if st.inputTokens != kernel.BotCompactTokens+4_000 {
		t.Fatalf("inflow=%d", st.inputTokens)
	}
}

// TestResetACPContextUsageClearsOccupancyKeepsInflow 真压后占用归零，累计流入保留。
func TestResetACPContextUsageClearsOccupancyKeepsInflow(t *testing.T) {
	m := &Manager{
		acpSessionUsage: map[string]*acpSessionUsageState{
			"s1": {inputTokens: 200_000, outputTokens: 10_000, contextUsedTokens: 160_000, settledTokens: 180_000},
		},
	}
	m.resetACPContextUsage("s1")
	m.mu.RLock()
	st := m.acpSessionUsage["s1"]
	used, settled, input := st.contextUsedTokens, st.settledTokens, st.inputTokens
	m.mu.RUnlock()
	if used != 0 {
		t.Fatalf("used=%d want 0", used)
	}
	if settled != 210_000 {
		t.Fatalf("settled=%d want 210000", settled)
	}
	if input != 200_000 {
		t.Fatalf("input=%d must stay", input)
	}
}

// TestApplyACPUsageUpdateOverridesEstimate 真推到 usage_update 时用实测占用覆盖估算值。
func TestApplyACPUsageUpdateOverridesEstimate(t *testing.T) {
	m := &Manager{acpSessionUsage: map[string]*acpSessionUsageState{"s1": {inputTokens: 100, outputTokens: 50}}}
	usage := m.applyACPUsageUpdate("s1", map[string]any{"used": 40_000, "size": 200_000})
	if usage == nil {
		t.Fatal("nil contextUsage")
	}
	if got, _ := usage["percentage"].(float64); got != 20 {
		t.Fatalf("percentage=%v want 20", usage["percentage"])
	}
	m.mu.RLock()
	st := m.acpSessionUsage["s1"]
	used, input, output := st.contextUsedTokens, st.inputTokens, st.outputTokens
	m.mu.RUnlock()
	if used != 40_000 {
		t.Fatalf("contextUsedTokens=%d want 40000", used)
	}
	if input != 100 || output != 50 {
		t.Fatalf("sessionUsage must stay cumulative, got %d/%d", input, output)
	}
}

func TestApplyACPUsageUpdateRejectsInvalidBounds(t *testing.T) {
	m := &Manager{acpSessionUsage: map[string]*acpSessionUsageState{"s1": {}}}
	for _, update := range []map[string]any{
		{"used": -1, "size": 200_000},
		{"used": 10, "size": 0},
		{},
	} {
		if usage := m.applyACPUsageUpdate("s1", update); usage != nil {
			t.Fatalf("update=%v usage=%v want nil", update, usage)
		}
	}
}

func TestAcpOutputLineCount(t *testing.T) {
	if got := acpOutputLineCount(""); got != 0 {
		t.Fatalf("empty=%d", got)
	}
	if got := acpOutputLineCount("a\nb\n"); got != 2 {
		t.Fatalf("two lines=%d", got)
	}
}
