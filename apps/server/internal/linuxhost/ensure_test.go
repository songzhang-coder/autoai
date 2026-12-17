package linuxhost

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"autoai/agent/internal/desktop"
)

func TestEnsureWorkspaceForeignDeviceOffline(t *testing.T) {
	root := t.TempDir()
	desk := desktop.NewManager(root)
	user := "u-ws"
	id := "rt-offline000000001"
	if err := desk.RememberClientTerminal(desktop.DeviceInfo{
		DeviceID: id, UserID: user, Hostname: "box", OS: "linux",
		WorkspaceRoot: "/home/autoai",
	}); err != nil {
		t.Fatal(err)
	}

	// 本机/SSH 终端仍在列表但离线：保留绑定，不改绑云桌面。
	_, err := EnsureWorkspace(context.Background(), nil, desk, user, id)
	if err == nil {
		t.Fatal("expected offline error")
	}
	if !errors.Is(err, desktop.ErrDeviceOffline) {
		t.Fatalf("want ErrDeviceOffline, got %v", err)
	}
}

func TestResolveWorkspaceDeviceMissingUsesUbuntuWhenHostNil(t *testing.T) {
	desk := desktop.NewManager(t.TempDir())
	id, err := resolveWorkspaceDevice(context.Background(), nil, desk, "u-miss", "rt-gone00000000001")
	if err != nil {
		t.Fatal(err)
	}
	if id != "rt-gone00000000001" {
		t.Fatalf("host=nil should keep id, got %q", id)
	}
}

func TestEnsureWorkspaceProvisions(t *testing.T) {
	desk := desktop.NewManager(t.TempDir())
	user := "u-ws-ready"
	id := "rt-foreigndevice0007"
	if err := desk.RememberClientTerminal(desktop.DeviceInfo{
		DeviceID: id, UserID: user, Hostname: "box", OS: "linux",
		WorkspaceRoot: "/home/autoai",
	}); err != nil {
		t.Fatal(err)
	}
	desk.Devices().Upsert(desktop.DeviceInfo{
		DeviceID: id, UserID: user, Kind: desktop.DeviceKindClient, OS: "linux",
		WorkspaceRoot: "/home/autoai",
		Capabilities:  []string{"exec", "fs", "pty"},
	}, func(any) error { return nil })
	var called atomic.Bool
	desk.SetProvisioner(func(context.Context, string, desktop.Desktop) error {
		called.Store(true)
		return nil
	})
	d, err := EnsureWorkspace(context.Background(), nil, desk, user, id)
	if err != nil {
		t.Fatal(err)
	}
	ReleaseWorkspace(nil, desk, user, d.DeviceID())
	if !called.Load() {
		t.Fatal("EnsureWorkspace must provision")
	}
}

func TestEnsureDeviceSkipsProvision(t *testing.T) {
	desk := desktop.NewManager(t.TempDir())
	user := "u-rc-only"
	id := "rt-androiddevice0001"
	desk.Devices().Upsert(desktop.DeviceInfo{
		DeviceID: id, UserID: user, Kind: desktop.DeviceKindClient, OS: "android",
		Capabilities: []string{desktop.RCProtocol},
	}, func(any) error { return nil })
	var called atomic.Bool
	desk.SetProvisioner(func(context.Context, string, desktop.Desktop) error {
		called.Store(true)
		return nil
	})
	d, err := EnsureDevice(context.Background(), nil, desk, user, id)
	if err != nil {
		t.Fatal(err)
	}
	ReleaseWorkspace(nil, desk, user, d.DeviceID())
	if called.Load() {
		t.Fatal("EnsureDevice must skip workspace provision")
	}
	if _, err := EnsureWorkspace(context.Background(), nil, desk, user, id); err == nil {
		t.Fatal("android remote debug must not become workspace")
	}
}

func TestReleaseWorkspaceNoop(t *testing.T) {
	root := t.TempDir()
	desk := desktop.NewManager(root)
	host := New(desk, "http://127.0.0.1:8765")
	ReleaseWorkspace(host, desk, "u-rel", "rt-offline000000001")
}

func TestPrepareGuestEnvKeepsHTTPOrigin(t *testing.T) {
	root := t.TempDir()
	deskMgr := desktop.NewManager(root)
	host := New(deskMgr, "http://127.0.0.1:8765")
	env := map[string]string{"AUTOAI_HTTP_ORIGIN": "http://10.0.0.5:8765", "X": "1"}
	out, err := PrepareGuestEnv(host, deskMgr, "u1", nil, env)
	if err != nil {
		t.Fatal(err)
	}
	if out["AUTOAI_HTTP_ORIGIN"] != "http://10.0.0.5:8765" {
		t.Fatalf("origin rewritten: %q", out["AUTOAI_HTTP_ORIGIN"])
	}
	if out["X"] != "1" {
		t.Fatalf("env copy broken: %#v", out)
	}
}
