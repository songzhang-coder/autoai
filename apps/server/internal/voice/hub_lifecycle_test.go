package voice

import "testing"

func TestAttachReplacesClosedBridge(t *testing.T) {
	h := NewHub(nil)
	br := newBridge(h, "s1", "u1", Config{BaseURL: "wss://x/v1/realtime"}, nil)
	h.byID["s1"] = br
	br.finish("test")
	if !br.isClosed() {
		t.Fatal("expected closed")
	}
	if _, ok := h.byID["s1"]; ok {
		t.Fatal("closed bridge should be dropped from hub")
	}
	br2 := newBridge(h, "s1", "u1", Config{BaseURL: "wss://x/v1/realtime"}, nil)
	h.byID["s1"] = br2
	if h.byID["s1"] == br {
		t.Fatal("should not reuse closed bridge")
	}
	if br2.isClosed() {
		t.Fatal("new bridge must be open")
	}
}
