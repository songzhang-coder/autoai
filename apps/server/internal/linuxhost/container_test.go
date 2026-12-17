package linuxhost

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestShouldCreateDesktopContainer(t *testing.T) {
	if shouldCreateDesktopContainer(true) {
		t.Fatal("existing desktop must be started, not created")
	}
	if !shouldCreateDesktopContainer(false) {
		t.Fatal("first desktop must be created")
	}
}

func TestDesktopOwns(t *testing.T) {
	dir := t.TempDir()
	info, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatal("stat")
	}
	got := desktopOwns(info)
	want := int(st.Uid) == desktopUID && int(st.Gid) == desktopGID
	if got != want {
		t.Fatalf("desktopOwns=%v want %v uid=%d gid=%d", got, want, st.Uid, st.Gid)
	}
}

func TestPrepareWorkspaceVolumeLeavesChildren(t *testing.T) {
	dir := t.TempDir()
	child := filepath.Join(dir, "keep")
	if err := os.WriteFile(child, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(child)
	if err != nil {
		t.Fatal(err)
	}
	beforeSt := before.Sys().(*syscall.Stat_t)

	info, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	switch {
	case desktopOwns(info), os.Geteuid() == 0:
		if err := prepareWorkspaceVolume(dir); err != nil {
			t.Fatal(err)
		}
	}

	if os.Geteuid() == 0 {
		afterRoot, err := os.Lstat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if !desktopOwns(afterRoot) {
			t.Fatal("workspace root must be 1000:1000")
		}
	}

	after, err := os.Lstat(child)
	if err != nil {
		t.Fatal(err)
	}
	afterSt := after.Sys().(*syscall.Stat_t)
	if afterSt.Uid != beforeSt.Uid || afterSt.Gid != beforeSt.Gid {
		t.Fatal("prepare must not chown files inside the workspace")
	}
}
