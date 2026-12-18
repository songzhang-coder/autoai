package linuxhost

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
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
	// 非 root 且非 1000:1000 的 CI 用户没有 CAP_CHOWN：通过 seam 模拟 chown 成功，
	// 让该测试在 root / uid=1000 / 其它非 root uid 下都真实执行 prepareWorkspaceVolume。
	prev := lchown
	calls := 0
	lchown = func(path string, uid, gid int) error {
		calls++
		if os.Geteuid() == 0 {
			return prev(path, uid, gid)
		}
		return nil
	}
	t.Cleanup(func() { lchown = prev })

	if err := prepareWorkspaceVolume(dir); err != nil {
		t.Fatal(err)
	}
	if desktopOwns(info) {
		if calls != 0 {
			t.Fatalf("unexpected lchown calls=%d for already desktop-owned workspace", calls)
		}
	} else if calls != 1 {
		t.Fatalf("lchown calls=%d want 1", calls)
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

// TestChownWorkspaceRootUsesLchownSeam 证明 chownWorkspaceRoot 调用可注入 seam，
// 且 seam 返回的错误会带路径包装后向上返回（不被吞掉）。
func TestChownWorkspaceRootUsesLchownSeam(t *testing.T) {
	dir := t.TempDir()
	info, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if desktopOwns(info) {
		// 当前进程恰好是 1000:1000 时临时目录会被 desktopOwns 短路；
		// 用 root 所有的临时目录根覆盖真正进入 lchown 分支的路径。
		dir = filepath.Clean(os.TempDir())
		info, err = os.Lstat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if desktopOwns(info) {
			t.Fatalf("cannot find a path not owned by %d:%d for seam test: %s", desktopUID, desktopGID, dir)
		}
	}

	prev := lchown
	calls := 0
	var gotPath string
	var gotUID, gotGID int
	lchown = func(path string, uid, gid int) error {
		calls++
		gotPath, gotUID, gotGID = path, uid, gid
		return errors.New("injected lchown failure")
	}
	t.Cleanup(func() { lchown = prev })

	err = chownWorkspaceRoot(dir)
	if calls != 1 {
		t.Fatalf("lchown calls=%d want 1", calls)
	}
	if gotPath != dir || gotUID != desktopUID || gotGID != desktopGID {
		t.Fatalf("lchown(%q,%d,%d) want (%q,%d,%d)", gotPath, gotUID, gotGID, dir, desktopUID, desktopGID)
	}
	if err == nil || !strings.Contains(err.Error(), "workspace "+dir) || !strings.Contains(err.Error(), "injected lchown failure") {
		t.Fatalf("chown error=%v want wrapped injected failure", err)
	}
}
