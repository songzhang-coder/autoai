package perm

import "testing"

func TestBrokerRespondAndDenyAll(t *testing.T) {
	b := NewBroker()
	id, ch := b.Ask()
	if !b.Respond(Response{RequestID: id, Behavior: "allow"}) {
		t.Fatal("respond")
	}
	resp := <-ch
	if resp.Behavior != "allow" {
		t.Fatalf("behavior=%q", resp.Behavior)
	}

	id2, ch2 := b.Ask()
	b.DenyAll()
	resp2 := <-ch2
	if resp2.RequestID != id2 || resp2.Behavior != "deny" {
		t.Fatalf("denyAll=%+v", resp2)
	}
}
