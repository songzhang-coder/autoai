package stream

import (
	"testing"
	"time"
)

func TestCoalescerRules(t *testing.T) {
	clock := time.Unix(0, 0)
	c := &Coalescer{interval: 150 * time.Millisecond, now: func() time.Time { return clock }}
	if !c.Add("a", true) {
		t.Fatal("first chunk flushes")
	}
	if c.Add("b", false) {
		t.Fatal("chunk inside interval is held")
	}
	if !c.Add("c\n", false) {
		t.Fatal("newline flushes")
	}
	if c.TakePending() {
		t.Fatal("flush clears pending")
	}
	c.Add("d", false)
	clock = clock.Add(150 * time.Millisecond)
	if !c.Add("e", false) {
		t.Fatal("interval elapsed flushes")
	}
	c.Add("f", false)
	if !c.TakePending() || c.TakePending() {
		t.Fatal("TakePending reports once")
	}
}
