package sessionenv

import (
	"path/filepath"
	"testing"
)

func TestResolveCWD_DefaultDotFallsBackToOper(t *testing.T) {
	oper := filepath.Join(t.TempDir(), "agent-runtime", "ecb", "projects", "0", "users", "alice")
	// 空和 "." 都落到 oper（用户目录根）。
	for _, in := range []string{"", "."} {
		got, ok := ResolveCWD(in, oper)
		if !ok {
			t.Fatalf("ResolveCWD(%q) expected ok", in)
		}
		want, _ := filepath.Abs(oper)
		if got != want {
			t.Fatalf("ResolveCWD(%q) got %q want %q", in, got, want)
		}
	}
}

func TestResolveCWD_RelativeNameResolvesUnderOper(t *testing.T) {
	oper := filepath.Join(t.TempDir(), "agent-runtime", "ecb", "projects", "0", "users", "alice")
	// 相对名落到 oper/<name>。
	got, ok := ResolveCWD("ecb", oper)
	if !ok {
		t.Fatal("expected ok")
	}
	want, _ := filepath.Abs(filepath.Join(oper, "ecb"))
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestResolveCWD_AbsolutePathRejected(t *testing.T) {
	// 不支持绝对路径；无论存在与否都失败。
	dir := t.TempDir()
	if _, ok := ResolveCWD(dir, "/whatever/oper"); ok {
		t.Fatal("absolute CWD should be rejected")
	}
	if _, ok := ResolveCWD("/nonexistent/path/abc", "/whatever"); ok {
		t.Fatal("absolute CWD should be rejected")
	}
}

func TestResolveCWD_RelativeNameRejectsTraversal(t *testing.T) {
	oper := filepath.Join(t.TempDir(), "oper")
	for _, bad := range []string{"..", "a/b", `a\b`} {
		if _, ok := ResolveCWD(bad, oper); ok {
			t.Fatalf("expected fail for %q", bad)
		}
	}
}

func TestResolveCWD_EmptyOperFails(t *testing.T) {
	// 无 oper 时无论默认还是相对名都无落点。
	for _, in := range []string{"", ".", "ecb"} {
		if _, ok := ResolveCWD(in, ""); ok {
			t.Fatalf("expected fail for %q with empty oper", in)
		}
	}
}
