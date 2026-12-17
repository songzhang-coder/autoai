package desktop

import "testing"

func TestRememberClientTerminalUsesHostname(t *testing.T) {
	root := t.TempDir()
	m := NewManager(root)
	user := "u-host"
	rec, err := m.CreateUserDevice(user, "工作环境", "darwin")
	if err != nil {
		t.Fatal(err)
	}
	claimed := "rt-abcd1234ef567890"
	bound, err := m.ClaimUserDevice(user, rec.Token, claimed)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.RememberClientTerminal(DeviceInfo{
		DeviceID: bound.DeviceID, UserID: user, Hostname: "DESKTOP-ABC.local", OS: "darwin",
		WorkspaceRoot: "/Users/a",
	}); err != nil {
		t.Fatal(err)
	}
	views, err := m.ListTerminals(user)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range views {
		if v.ID != bound.DeviceID {
			continue
		}
		if v.DisplayName != "DESKTOP-ABC" {
			t.Fatalf("want machine name DESKTOP-ABC, got %q", v.DisplayName)
		}
		return
	}
	t.Fatal("terminal missing")
}

func TestListTerminalsExposesDeviceCapabilities(t *testing.T) {
	root := t.TempDir()
	m := NewManager(root)
	user := "u-caps"
	rec, err := m.CreateUserDevice(user, "SSH", "linux")
	if err != nil {
		t.Fatal(err)
	}
	claimed := "rt-aabbccddeeff0011"
	bound, err := m.ClaimUserDevice(user, rec.Token, claimed)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.RememberClientTerminal(DeviceInfo{
		DeviceID: bound.DeviceID, UserID: user, Hostname: "box", OS: "linux",
		WorkspaceRoot: "/home/u", Capabilities: []string{"exec", "fs", "pty"},
	}); err != nil {
		t.Fatal(err)
	}
	m.devices.Upsert(DeviceInfo{
		DeviceID: bound.DeviceID, UserID: user, Kind: DeviceKindClient, OS: "linux", Hostname: "box",
		Capabilities: []string{"exec", "fs", "pty", "proc", "search"},
	}, func(any) error { return nil })

	views, err := m.ListTerminals(user)
	if err != nil {
		t.Fatal(err)
	}
	var found *TerminalView
	for i := range views {
		if views[i].ID == bound.DeviceID {
			found = &views[i]
			break
		}
	}
	if found == nil {
		t.Fatal("terminal missing")
	}
	if HasCapability(found.Capabilities, RCProtocol) {
		t.Fatalf("headless linux must not expose rc2: %v", found.Capabilities)
	}
	if !found.Online || !found.WorkspaceOk {
		t.Fatalf("online/workspace: %+v", found)
	}

	m.devices.Upsert(DeviceInfo{
		DeviceID: bound.DeviceID, UserID: user, Kind: DeviceKindClient, OS: "linux", Hostname: "box",
		Capabilities: []string{"exec", "fs", "pty", "proc", "search", RCProtocol},
	}, func(any) error { return nil })
	views, err = m.ListTerminals(user)
	if err != nil {
		t.Fatal(err)
	}
	for i := range views {
		if views[i].ID == bound.DeviceID {
			if !HasCapability(views[i].Capabilities, RCProtocol) {
				t.Fatalf("expected rc2 after DISPLAY/backend online: %v", views[i].Capabilities)
			}
			return
		}
	}
	t.Fatal("terminal missing after upsert")
}

func TestPlatformLinuxTerminalCapabilities(t *testing.T) {
	root := t.TempDir()
	m := NewManager(root)
	user := "u-plat"
	rec, err := m.EnsurePlatformLinuxDevice(user)
	if err != nil {
		t.Fatal(err)
	}
	claimed := "rt-abcdef0123456789"
	bound, err := m.ClaimUserDevice(user, rec.Token, claimed)
	if err != nil {
		t.Fatal(err)
	}
	m.devices.Upsert(DeviceInfo{
		DeviceID: bound.DeviceID, UserID: user, Kind: DeviceKindClient, OS: "linux",
		Capabilities: []string{"exec", "fs", "pty", "cdp", RCProtocol},
	}, func(any) error { return nil })
	if err := m.RememberClientTerminal(DeviceInfo{
		DeviceID: bound.DeviceID, UserID: user, OS: "linux",
		Capabilities: []string{"exec", "fs", "pty", "cdp", RCProtocol},
	}); err != nil {
		t.Fatal(err)
	}
	views, err := m.ListTerminals(user)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range views {
		if v.ID == bound.DeviceID {
			if v.ProvisionedBy != TerminalProvisionedByPlatform {
				t.Fatalf("expected platform provisioned: %+v", v)
			}
			if !HasCapability(v.Capabilities, RCProtocol) {
				t.Fatalf("platform linux should expose rc2: %v", v.Capabilities)
			}
			return
		}
	}
	t.Fatal("platform linux terminal missing")
}

func TestAndroidRemoteDebugNotWorkspace(t *testing.T) {
	root := t.TempDir()
	m := NewManager(root)
	user := "u-and"
	rec, err := m.CreateUserDevice(user, "Android", "android")
	if err != nil {
		t.Fatal(err)
	}
	claimed := "rt-0123456789abcdef"
	bound, err := m.ClaimUserDevice(user, rec.Token, claimed)
	if err != nil {
		t.Fatal(err)
	}
	m.devices.Upsert(DeviceInfo{
		DeviceID: bound.DeviceID, UserID: user, Kind: DeviceKindClient, OS: "android",
		Capabilities: []string{RCProtocol},
	}, func(any) error { return nil })
	if err := m.RememberClientTerminal(DeviceInfo{
		DeviceID: bound.DeviceID, UserID: user, OS: "android", Hostname: "android",
		Capabilities: []string{RCProtocol},
	}); err != nil {
		t.Fatal(err)
	}
	views, err := m.ListTerminals(user)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range views {
		if v.ID != bound.DeviceID {
			continue
		}
		if v.WorkspaceOk {
			t.Fatalf("android remote debug must not be workspace: %+v", v)
		}
		if !v.Online || !HasCapability(v.Capabilities, RCProtocol) {
			t.Fatalf("android should be online rc2: %+v", v)
		}
		return
	}
	t.Fatal("android terminal missing")
}
