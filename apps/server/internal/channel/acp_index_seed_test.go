package channel

import (
	"testing"

	"autoai/agent/internal/runner"
)

func TestSnapshotDisplayNextIndexPrefersNextIndex(t *testing.T) {
	snap := runner.RuntimeConfigSnapshot{
		Messages:  make([]map[string]any, 3),
		NextIndex: 21253,
	}
	if got := snapshotDisplayNextIndex(snap); got != 21253 {
		t.Fatalf("got %d want 21253", got)
	}
	snap.NextIndex = 0
	if got := snapshotDisplayNextIndex(snap); got != 3 {
		t.Fatalf("fallback got %d want 3", got)
	}
}

func TestSeedACPNextIndexOnlyRaises(t *testing.T) {
	m := &Manager{acpNextIndex: map[string]int{"s1": 100}}
	m.seedACPNextIndex("s1", 7)
	if m.acpNextIndex["s1"] != 100 {
		t.Fatalf("must not lower: %d", m.acpNextIndex["s1"])
	}
	m.seedACPNextIndex("s1", 21253)
	if m.acpNextIndex["s1"] != 21253 {
		t.Fatalf("raise got %d", m.acpNextIndex["s1"])
	}
}

func TestSeedACPTranscriptFromSnapshotUsesNextIndexNotMessageCount(t *testing.T) {
	m := &Manager{}
	snap := runner.RuntimeConfigSnapshot{
		Messages:  make([]map[string]any, 7),
		NextIndex: 21253,
	}
	m.seedACPTranscriptFromSnapshot(t.Context(), "s-switch", snap)
	if got := m.acpNextIndex["s-switch"]; got != 21253 {
		t.Fatalf("seed=%d want 21253 (not len(Messages)=7)", got)
	}
}
