package runtimepkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"autoai/agent/internal/desktop/desktoptest"
)

func TestRelFromCWD_AllowsOutsideSessionCWD(t *testing.T) {
	req := cwdRequest{cwd: "proj/a"}

	got, err := relFromCWD(req, "../b/file.txt")
	if err != nil {
		t.Fatalf("relFromCWD: %v", err)
	}
	if got != "../b/file.txt" {
		t.Fatalf("got %q", got)
	}

	got, err = relFromCWD(req, "/home/autoai/other/x")
	if err != nil {
		t.Fatalf("guest abs: %v", err)
	}
	if got != "../../other/x" {
		t.Fatalf("guest abs got %q", got)
	}

	if _, err := relFromCWD(req, "../../.."); err == nil {
		t.Fatal("expected escape workspace")
	} else if !strings.Contains(err.Error(), "escapes workspace") {
		t.Fatalf("err=%v", err)
	}

	got, err = relFromCWD(req, "/etc/passwd")
	if err != nil {
		t.Fatalf("device abs: %v", err)
	}
	if got != "/etc/passwd" {
		t.Fatalf("device abs got %q", got)
	}

	got, err = relFromCWD(req, `C:/Windows/System32/drivers/etc/hosts`)
	if err != nil {
		t.Fatalf("windows abs: %v", err)
	}
	if got != "C:/Windows/System32/drivers/etc/hosts" {
		t.Fatalf("windows abs got %q", got)
	}
}

func TestRelFromCWD_BindRootAbs(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "proj", "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	desk := desktoptest.NewLocalDesktop("u", root)
	req := cwdRequest{desk: desk, cwd: "proj/a"}

	got, err := relFromCWD(req, filepath.ToSlash(filepath.Join(root, "proj", "a", "file.txt")))
	if err != nil {
		t.Fatalf("under bind: %v", err)
	}
	if got != "file.txt" {
		t.Fatalf("under bind got %q", got)
	}

	got, err = relFromCWD(req, filepath.ToSlash(filepath.Join(root, "other", "x")))
	if err != nil {
		t.Fatalf("sibling under bind: %v", err)
	}
	if got != "../../other/x" {
		t.Fatalf("sibling got %q", got)
	}
}

func TestCwdRequestTarget_Abs(t *testing.T) {
	req := cwdRequest{cwd: "proj/a"}
	if got := req.target("/etc/passwd"); got != "/etc/passwd" {
		t.Fatalf("abs target got %q", got)
	}
	if got := req.target("file.txt"); got != "proj/a/file.txt" {
		t.Fatalf("rel target got %q", got)
	}
	if got := req.target(""); got != "proj/a" {
		t.Fatalf("empty target got %q", got)
	}
}

func TestUploadResponsePathIsWorkspaceRoot(t *testing.T) {
	// 上传回包与 Desktop 写入目标一致：工作区根相对路径，便于 @workspace/…。
	req := cwdRequest{cwd: "bot-11111111-2222-4333-8444-555555555555"}
	destRel := "paste-mxifa1li.png"
	got := req.target(destRel)
	want := "bot-11111111-2222-4333-8444-555555555555/paste-mxifa1li.png"
	if got != want {
		t.Fatalf("upload path got %q want %q", got, want)
	}
}

func TestFilenameGlobPattern(t *testing.T) {
	got := filenameGlobPattern("Foo*.go")
	want := "*[fF][oO][oO]\\*.[gG][oO]*"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSortCwdEntries(t *testing.T) {
	entries := []cwdEntry{
		{Type: "file", Name: "b.txt"},
		{Type: "dir", Name: "Z"},
		{Type: "file", Name: "A.txt"},
		{Type: "dir", Name: "a"},
	}
	sortCwdEntries(entries)
	order := make([]string, len(entries))
	for i, e := range entries {
		order[i] = e.Type + ":" + e.Name
	}
	want := []string{"dir:a", "dir:Z", "file:A.txt", "file:b.txt"}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v want %v", order, want)
	}
}
