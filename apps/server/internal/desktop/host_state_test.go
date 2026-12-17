package desktop

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHostDirOutsideMount(t *testing.T) {
	root := t.TempDir()
	user := "u-state"
	host, err := HostDir(root, user)
	if err != nil {
		t.Fatal(err)
	}
	mount, err := UserDir(root, user)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(host) != filepath.Join(root, "host") {
		t.Fatalf("host=%q", host)
	}
	if filepath.Dir(mount) != filepath.Join(root, "users") {
		t.Fatalf("mount=%q", mount)
	}
}

func TestStateFileMigratesOutOfMount(t *testing.T) {
	root := t.TempDir()
	user := "u-mig"
	legacy := filepath.Join(root, "users", user, "runtime-devices.json")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte(`{"devices":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := ReadStateFile(root, user, userDevicesFileName)
	if err != nil || string(raw) != `{"devices":[]}` {
		t.Fatalf("read=%q err=%v", raw, err)
	}
	host, err := StateFile(root, user, userDevicesFileName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(host); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatal("legacy must leave the mount")
	}
}
