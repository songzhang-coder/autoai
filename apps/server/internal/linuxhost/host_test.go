package linuxhost

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"autoai/agent/internal/desktop"
)

func TestMigrateDeviceIDAndOwns(t *testing.T) {
	root := t.TempDir()
	desk := desktop.NewManager(root)
	host := New(desk, "http://127.0.0.1:8765")
	user := "u-host"

	rec, err := desk.EnsurePlatformLinuxDevice(user)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Token == "" {
		t.Fatal("platform ticket token missing")
	}
	claimed := "rt-1111222233334444"
	bound, err := desk.ClaimUserDevice(user, rec.Token, claimed)
	if err != nil {
		t.Fatal(err)
	}
	id := bound.DeviceID
	_ = host.writeState(user, desktop.PlatformFlavorUbuntu, id)

	if !host.Owns(user, id) {
		t.Fatalf("should own %q", id)
	}
	if !host.Owns(user, LegacyDockerTerminalID) {
		t.Fatal("should own legacy docker id")
	}
	if host.Owns(user, "rt-someoneelsesdevice1") {
		t.Fatal("must not own foreign device")
	}

	migrated := host.MigrateDeviceID(user, LegacyDockerTerminalID)
	if migrated != id {
		t.Fatalf("migrate docker: got %q want %q", migrated, id)
	}
	if got := host.MigrateDeviceID(user, "rt-selfownedevice01"); got != "rt-selfownedevice01" {
		t.Fatalf("migrate passthrough: %q", got)
	}

	if _, err := desk.GetUserDevice(user, id); err != nil {
		t.Fatal(err)
	}
	if host.readState(user, desktop.PlatformFlavorUbuntu) != id {
		t.Fatalf("state file missing under %s", filepath.Join(root, "host", user))
	}
}

func TestEnsureIfOwnedNoopForForeign(t *testing.T) {
	root := t.TempDir()
	desk := desktop.NewManager(root)
	host := New(desk, "http://127.0.0.1:8765")
	user := "u-foreign"

	live, handled, err := host.EnsureIfOwned(context.Background(), user, "rt-foreigndevice0001")
	if err != nil {
		t.Fatal(err)
	}
	if handled {
		t.Fatal("foreign device must not be handled")
	}
	if live != "rt-foreigndevice0001" {
		t.Fatalf("live=%q", live)
	}
}

func TestEnsureWorkspaceMigratesDocker(t *testing.T) {
	root := t.TempDir()
	desk := desktop.NewManager(root)
	host := New(desk, "http://127.0.0.1:8765")
	user := "u-migrate"

	rec, err := desk.EnsurePlatformLinuxDevice(user)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := desk.ClaimUserDevice(user, rec.Token, "rt-aaaabbbbccccdddd")
	if err != nil {
		t.Fatal(err)
	}
	_ = host.writeState(user, desktop.PlatformFlavorUbuntu, bound.DeviceID)
	got := host.MigrateDeviceID(user, "docker")
	if got != bound.DeviceID {
		t.Fatalf("got %q want %q", got, bound.DeviceID)
	}
}

func TestEnsureEnrollmentTicketOnly(t *testing.T) {
	root := t.TempDir()
	desk := desktop.NewManager(root)
	host := New(desk, "http://127.0.0.1:8765")
	user := "u-ticket"

	id, err := host.EnsureEnrollment(user)
	if err != nil {
		t.Fatal(err)
	}
	if id != "" {
		t.Fatalf("ticket-only enrollment must return empty id, got %q", id)
	}
	rec, err := desk.EnsurePlatformLinuxDevice(user)
	if err != nil || rec.Token == "" {
		t.Fatalf("platform ticket missing: %+v %v", rec, err)
	}
}

func TestDestroyClearsState(t *testing.T) {
	root := t.TempDir()
	desk := desktop.NewManager(root)
	host := New(desk, "http://127.0.0.1:8765")
	user := "u-destroy"
	id := "rt-destroydevice0001"
	if err := host.writeState(user, desktop.PlatformFlavorUbuntu, id); err != nil {
		t.Fatal(err)
	}
	userDir, err := desktop.UserDir(root, user)
	if err != nil {
		t.Fatal(err)
	}
	ws := workspaceDir(userDir, desktop.PlatformFlavorUbuntu)
	if err := os.MkdirAll(filepath.Join(ws, ".keep"), 0o755); err != nil {
		t.Fatal(err)
	}
	host.Destroy(user, id)
	if host.readState(user, desktop.PlatformFlavorUbuntu) != "" {
		t.Fatal("state file should be cleared")
	}
	if _, err := os.Stat(ws); !os.IsNotExist(err) {
		t.Fatalf("workspace %s should be removed, err=%v", ws, err)
	}
}
