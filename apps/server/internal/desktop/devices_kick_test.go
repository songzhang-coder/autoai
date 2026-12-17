package desktop

import "testing"

func TestSetKickKeepsCurrentOnRefresh(t *testing.T) {
	reg := NewDeviceRegistry()
	reg.Upsert(DeviceInfo{
		DeviceID: "rt-aaaabbbbccccdddd",
		UserID:   "u1",
		Kind:     DeviceKindClient,
	}, func(any) error { return nil })

	closed := false
	kick := func() { closed = true }
	reg.SetKick("rt-aaaabbbbccccdddd", kick)
	reg.SetKick("rt-aaaabbbbccccdddd", kick)
	if closed {
		t.Fatal("heartbeat SetKick must keep the current control connection")
	}
}

func TestStealKickClosesPrevious(t *testing.T) {
	reg := NewDeviceRegistry()
	reg.Upsert(DeviceInfo{
		DeviceID: "rt-aaaabbbbccccdddd",
		UserID:   "u1",
		Kind:     DeviceKindClient,
	}, func(any) error { return nil })

	oldClosed := false
	reg.SetKick("rt-aaaabbbbccccdddd", func() { oldClosed = true })
	old := reg.StealKick("rt-aaaabbbbccccdddd")
	if old == nil {
		t.Fatal("StealKick should return the previous closer")
	}
	old()
	if !oldClosed {
		t.Fatal("takeover should close the previous control connection")
	}
	reg.SetKick("rt-aaaabbbbccccdddd", func() {})
	if old := reg.StealKick("rt-aaaabbbbccccdddd"); old == nil {
		t.Fatal("new kick should be stored after StealKick")
	}
}
