package desktop

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func claimPlatformStart(m *Manager, claimed string) func(context.Context, string) (string, error) {
	return func(_ context.Context, userID string) (string, error) {
		rec, err := m.EnsurePlatformLinuxDevice(userID, PlatformFlavorUbuntu)
		if err != nil {
			return "", err
		}
		bound, err := m.ClaimUserDevice(userID, rec.Token, claimed)
		if err != nil {
			return "", err
		}
		if err := m.RememberClientTerminal(DeviceInfo{
			DeviceID: bound.DeviceID, UserID: userID, Hostname: "desk", OS: "linux",
			WorkspaceRoot: "/home/autoai",
		}); err != nil {
			return "", err
		}
		return bound.DeviceID, nil
	}
}

func waitPlatformTerminal(t *testing.T, m *Manager, userID string) TerminalView {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		view, ok, err := m.FindPlatformTerminal(userID)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			return view
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("platform desktop did not appear")
	return TerminalView{}
}

func TestSeedPlatformDesktopCreatesForNewUser(t *testing.T) {
	m := NewManager(t.TempDir())
	user := "u-seed-new"
	if err := m.MarkDesktopSeedPending(user); err != nil {
		t.Fatal(err)
	}
	if !m.SeedPlatformDesktop(user, claimPlatformStart(m, "rt-aaaabbbbcccc0001")) {
		t.Fatal("expected seeding")
	}
	view := waitPlatformTerminal(t, m, user)
	if view.ProvisionedBy != TerminalProvisionedByPlatform {
		t.Fatalf("bad view: %+v", view)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if m.desktopSeedStatus(user) == desktopSeedDone {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("seed status=%q", m.desktopSeedStatus(user))
}

func TestSeedPlatformDesktopSkipsWithoutPending(t *testing.T) {
	m := NewManager(t.TempDir())
	var started atomic.Bool
	start := func(ctx context.Context, userID string) (string, error) {
		started.Store(true)
		return claimPlatformStart(m, "rt-aaaabbbbcccc0002")(ctx, userID)
	}
	if m.SeedPlatformDesktop("u-seed-old", start) {
		t.Fatal("existing user should not seed")
	}
	time.Sleep(30 * time.Millisecond)
	if started.Load() {
		t.Fatal("start should not run")
	}
}

func TestSeedPlatformDesktopSkipsAfterUnbind(t *testing.T) {
	m := NewManager(t.TempDir())
	user := "u-seed-unbind"
	if err := m.MarkDesktopSeedPending(user); err != nil {
		t.Fatal(err)
	}
	start := claimPlatformStart(m, "rt-aaaabbbbcccc0003")
	if !m.SeedPlatformDesktop(user, start) {
		t.Fatal("expected seeding")
	}
	view := waitPlatformTerminal(t, m, user)
	if err := m.UnbindUserTerminal(user, view.ID); err != nil {
		t.Fatal(err)
	}
	if m.desktopSeedStatus(user) != desktopSeedDone {
		t.Fatalf("unbind should keep seed done, got %q", m.desktopSeedStatus(user))
	}
	var started atomic.Bool
	again := func(ctx context.Context, userID string) (string, error) {
		started.Store(true)
		return start(ctx, userID)
	}
	if m.SeedPlatformDesktop(user, again) {
		t.Fatal("unbind should not auto recreate")
	}
	time.Sleep(30 * time.Millisecond)
	if started.Load() {
		t.Fatal("start should not run after unbind")
	}
}

func onlinePlatform(m *Manager, userID, claimed string) (string, error) {
	id, err := claimPlatformStart(m, claimed)(context.Background(), userID)
	if err != nil {
		return "", err
	}
	m.devices.Upsert(DeviceInfo{
		DeviceID: id, UserID: userID, Kind: DeviceKindClient, OS: "linux",
		WorkspaceRoot: "/home/autoai",
		Capabilities:  []string{"exec", "fs", "pty"},
	}, func(any) error { return nil })
	return id, nil
}

func TestReadyWorkspaceRunsProvisioner(t *testing.T) {
	m := NewManager(t.TempDir())
	user := "u-ready"
	id, err := onlinePlatform(m, user, "rt-aaaabbbbcccc0005")
	if err != nil {
		t.Fatal(err)
	}
	var called atomic.Bool
	m.SetProvisioner(func(context.Context, string, Desktop) error {
		called.Store(true)
		return nil
	})
	d, err := m.ReadyWorkspace(context.Background(), user, id)
	if err != nil {
		t.Fatal(err)
	}
	m.Release(user, d.DeviceID())
	if !called.Load() {
		t.Fatal("ReadyWorkspace must provision")
	}
}

func TestReadyWorkspaceRejectsRemoteDebug(t *testing.T) {
	m := NewManager(t.TempDir())
	user := "u-rc-only"
	id := "rt-androiddevice0002"
	m.devices.Upsert(DeviceInfo{
		DeviceID: id, UserID: user, Kind: DeviceKindClient, OS: "android",
		Capabilities: []string{RCProtocol},
	}, func(any) error { return nil })
	var called atomic.Bool
	m.SetProvisioner(func(context.Context, string, Desktop) error {
		called.Store(true)
		return nil
	})
	if _, err := m.ReadyWorkspace(context.Background(), user, id); err == nil {
		t.Fatal("remote debug device must not become workspace")
	}
	if called.Load() {
		t.Fatal("ReadyWorkspace must skip provision for remote debug")
	}
}

func TestSeedPlatformDesktopReadyWhenOnline(t *testing.T) {
	m := NewManager(t.TempDir())
	user := "u-seed-ready"
	var provisioned atomic.Bool
	m.SetProvisioner(func(context.Context, string, Desktop) error {
		provisioned.Store(true)
		return nil
	})
	if err := m.MarkDesktopSeedPending(user); err != nil {
		t.Fatal(err)
	}
	start := func(_ context.Context, userID string) (string, error) {
		return onlinePlatform(m, userID, "rt-aaaabbbbcccc0006")
	}
	if !m.SeedPlatformDesktop(user, start) {
		t.Fatal("expected seeding")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if m.desktopSeedStatus(user) == desktopSeedDone && provisioned.Load() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("seed status=%q provisioned=%v", m.desktopSeedStatus(user), provisioned.Load())
}

func TestSeedPlatformDesktopMarksDoneWhenExists(t *testing.T) {
	m := NewManager(t.TempDir())
	user := "u-seed-exists"
	if _, err := m.CreatePlatformTerminal(context.Background(), user, PlatformFlavorUbuntu, claimPlatformStart(m, "rt-aaaabbbbcccc0004")); err != nil {
		t.Fatal(err)
	}
	if m.SeedPlatformDesktop(user, func(context.Context, string) (string, error) {
		t.Fatal("start should not run")
		return "", nil
	}) {
		t.Fatal("existing desktop should not seed")
	}
	if m.desktopSeedStatus(user) != desktopSeedDone {
		t.Fatalf("status=%q", m.desktopSeedStatus(user))
	}
}
