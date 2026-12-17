package tools

import (
	"strings"
	"testing"
)

func TestRememberWriteKeepsFileEditable(t *testing.T) {
	cache := NewReadFileCache()
	cache.RememberRead("/tmp/a.go", 100, 1, 2000, "package a\n", false)
	if ok, msg := cache.RequireReadForEdit("/tmp/a.go", 100, "package a\n"); !ok {
		t.Fatalf("read file should be editable: %s", msg)
	}
	// 第一次编辑后的状态：内容已更新、mtime 前进。
	cache.RememberWrite("/tmp/a.go", 200, "package a\n\nfunc A() {}\n")
	if ok, msg := cache.RequireReadForEdit("/tmp/a.go", 200, "package a\n\nfunc A() {}\n"); !ok {
		t.Fatalf("连续编辑同一文件不应要求重读: %s", msg)
	}
	// 但 Read 仍要能返回真实内容：编辑结果里没有完整文件，所以写后不标记为「已读」。
	if ent, ok := cache.Get("/tmp/a.go"); !ok || ent.FromRead {
		t.Fatalf("写后应允许再次 Read 到真实内容（FromRead=false），got %+v", ent)
	}
}

func TestRememberWriteDetectsExternalChange(t *testing.T) {
	cache := NewReadFileCache()
	cache.RememberWrite("/tmp/a.go", 200, "package a\n")
	// 外部改动：mtime 前进且内容不同 → 要求重新 Read。
	if ok, _ := cache.RequireReadForEdit("/tmp/a.go", 300, "package a\n// external\n"); ok {
		t.Fatal("external change must require a fresh read")
	}
	// 外部改动但内容一致（touch）：允许继续编辑。
	if ok, msg := cache.RequireReadForEdit("/tmp/a.go", 300, "package a\n"); !ok {
		t.Fatalf("touch-only change should stay editable: %s", msg)
	}
}

func TestPartialReadAfterFullReadKeepsEditable(t *testing.T) {
	cache := NewReadFileCache()
	full := strings.Repeat("line\n", 320)
	cache.RememberRead("/tmp/a.go", 100, 1, 2000, full, false)
	// 之后模型又分片读了一次：不能把「已整读」降级成「部分读」，否则编辑会被拒。
	cache.RememberRead("/tmp/a.go", 100, 280, 50, "line\n", true)
	if ok, msg := cache.RequireReadForEdit("/tmp/a.go", 100, full); !ok {
		t.Fatalf("整读后的分片读不应让文件变回「未读」: %s", msg)
	}
}

func TestPartialReadOnlyExplainsHowToFix(t *testing.T) {
	cache := NewReadFileCache()
	content := strings.Repeat("line\n", 319) + "line"
	cache.RememberRead("/tmp/a.go", 100, 280, 50, "line\n", true)
	ok, msg := cache.RequireReadForEdit("/tmp/a.go", 100, content)
	if ok {
		t.Fatal("partial-only read must block editing")
	}
	for _, want := range []string{"partially", "280-329", "320"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message should mention %q, got %q", want, msg)
		}
	}
}
