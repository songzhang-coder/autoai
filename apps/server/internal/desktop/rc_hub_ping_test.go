package desktop

import "testing"

func TestRcPingPong(t *testing.T) {
	pong, ok := rcPingPong([]byte(`{"type":"ping","t":123.45}`))
	if !ok {
		t.Fatal("expected ping")
	}
	if string(pong) != `{"type":"pong","t":123.45}` {
		t.Fatalf("pong=%s", pong)
	}
	if _, ok := rcPingPong([]byte(`{"type":"ack","seq":1}`)); ok {
		t.Fatal("ack must not match")
	}
}
