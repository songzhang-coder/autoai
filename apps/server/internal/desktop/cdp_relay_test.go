package desktop

import (
	"testing"
	"time"
)

func TestCDPBridgeConnCloseDoesNotWaitPush(t *testing.T) {
	t.Parallel()
	reg := NewDeviceRegistry()
	block := make(chan struct{})
	reg.Upsert(DeviceInfo{DeviceID: "dev1", UserID: "u1", Kind: DeviceKindClient}, func(msg any) error {
		m, _ := msg.(map[string]any)
		if m != nil && m["type"] == "runtime.cdp.ws.close" {
			<-block
		}
		return nil
	})
	conn := reg.BeginCDPBridge("dev1", "b1")
	done := make(chan struct{})
	go func() {
		if err := conn.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Close blocked on device push")
	}
	close(block)
}
