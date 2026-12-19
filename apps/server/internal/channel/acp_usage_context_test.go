package channel

import "testing"

func TestApplyACPUsageUpdateSetsContextOccupancy(t *testing.T) {
	m := &Manager{acpSessionUsage: map[string]*acpSessionUsageState{"s1": {}}}
	got := m.applyACPUsageUpdate("s1", map[string]any{"used": float64(75), "size": float64(200)})
	if got == nil {
		t.Fatal("nil payload")
	}
	if used, _ := got["totalTokens"].(int); used != 75 {
		t.Fatalf("totalTokens=%v want 75", got["totalTokens"])
	}
	if pct, _ := got["percentage"].(float64); pct != 37.5 {
		t.Fatalf("percentage=%v want 37.5", got["percentage"])
	}
	if m.acpContextUsed("s1") != 75 {
		t.Fatalf("contextUsed=%d want 75", m.acpContextUsed("s1"))
	}
}

func TestResetACPContextUsageKeepsInflowAndClearsOccupancy(t *testing.T) {
	m := &Manager{acpSessionUsage: map[string]*acpSessionUsageState{
		"s1": {inputTokens: 900, outputTokens: 100, contextUsedTokens: 700},
	}}
	m.resetACPContextUsage("s1")
	if got := m.acpContextUsed("s1"); got != 0 {
		t.Fatalf("contextUsed=%d want 0", got)
	}
	st := m.acpSessionUsage["s1"]
	if st.settledTokens != 1000 || st.inputTokens != 900 || st.outputTokens != 100 {
		t.Fatalf("inflow changed: %+v", st)
	}
}
