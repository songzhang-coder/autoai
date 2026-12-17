package tools

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"autoai/agent/internal/desktop/desktoptest"
	"autoai/agent/internal/kernel"
)

func worktreeContext(dir string) *Context {
	return &Context{
		CWD:       dir,
		Env:       map[string]string{"CWD": dir, "WS_GIT_WORKTREE": dir},
		Desktop:   desktoptest.NewLocalDesktop("test", dir),
		ReadFiles: NewReadFileCache(),
	}
}

func TestReadWriteEdit(t *testing.T) {
	dir := t.TempDir()
	tc := worktreeContext(dir)
	ctx := context.Background()
	w := writeTool{}.Call(ctx, map[string]any{"file_path": "f.txt", "content": "aaa bbb aaa"}, tc)
	if w.IsError {
		t.Fatal(w.Content)
	}
	r := readTool{}.Call(ctx, map[string]any{"file_path": "f.txt"}, tc)
	if r.IsError || !strings.Contains(r.Content, "aaa bbb") {
		t.Fatalf("read=%q err=%v", r.Content, r.IsError)
	}
	e := editTool{}.Call(ctx, map[string]any{
		"file_path": "f.txt", "old_string": "bbb", "new_string": "ccc",
	}, tc)
	if e.IsError {
		t.Fatal(e.Content)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "f.txt"))
	if string(raw) != "aaa ccc aaa" {
		t.Fatalf("got %q", raw)
	}
}

func TestReadDedupUnchangedFile(t *testing.T) {
	dir := t.TempDir()
	tc := worktreeContext(dir)
	ctx := context.Background()
	w := writeTool{}.Call(ctx, map[string]any{"file_path": "f.txt", "content": "hello world"}, tc)
	if w.IsError {
		t.Fatal(w.Content)
	}
	first := readTool{}.Call(ctx, map[string]any{"file_path": "f.txt"}, tc)
	if first.IsError || !strings.Contains(first.Content, "hello world") {
		t.Fatalf("first read=%q err=%v", first.Content, first.IsError)
	}
	second := readTool{}.Call(ctx, map[string]any{"file_path": "f.txt"}, tc)
	if second.Content != FileUnchangedStub {
		t.Fatalf("second read should stub, got %q", second.Content)
	}
	e := editTool{}.Call(ctx, map[string]any{
		"file_path": "f.txt", "old_string": "world", "new_string": "there",
	}, tc)
	if e.IsError {
		t.Fatal(e.Content)
	}
	afterEdit := readTool{}.Call(ctx, map[string]any{"file_path": "f.txt"}, tc)
	if afterEdit.IsError || !strings.Contains(afterEdit.Content, "hello there") {
		t.Fatalf("after edit should re-read, got %q", afterEdit.Content)
	}
	if afterEdit.Content == FileUnchangedStub {
		t.Fatal("edit must invalidate read dedup")
	}
}

func TestBashWorkerRejectsChannelCLI(t *testing.T) {
	t.Parallel()
	for _, cmd := range []string{
		"im-cli im message pull -u user-d",
		"timeout 90 im-cli im message send --user user-d --text hi",
		`~/.local/bin/im-cli im message pull -u a`,
	} {
		res := bashTool{}.Call(context.Background(), map[string]any{"command": cmd}, &Context{Worker: true})
		if !res.IsError || !strings.Contains(res.Content, "im-cli") {
			t.Fatalf("cmd %q result %q", cmd, res.Content)
		}
	}
	other := bashTool{}.Call(context.Background(), map[string]any{"command": "go test ./..."}, &Context{Worker: true})
	if strings.Contains(other.Content, "im-cli") {
		t.Fatalf("work command rejected: %s", other.Content)
	}
}

func TestBashMissingCwd(t *testing.T) {
	t.Parallel()
	res := bashTool{}.Call(context.Background(), map[string]any{"command": "pwd"}, &Context{
		CWD: filepath.Join(t.TempDir(), "missing"),
	})
	// CWD 不存在时直接透传执行错误，不再做存在性兜底校验。
	if !res.IsError || res.Content == "" {
		t.Fatalf("expected error, got %q (isError=%v)", res.Content, res.IsError)
	}
}

func TestSessionEnvironOmitsModelRecordID(t *testing.T) {
	t.Parallel()
	got := sessionEnviron(map[string]string{
		"CWD":                            "/work",
		kernel.KeyModelProviderID:        "z-ai/glm-5.3-flash",
		kernel.KeySubtaskModelProviderID: "pool",
		kernel.KeySubtaskModelProviderRR: "1",
	})
	joined := strings.Join(got, "\n")
	if !strings.Contains(joined, "CWD=/work") {
		t.Fatalf("cwd missing: %v", got)
	}
	for _, leak := range []string{"LLM_PROVIDER_ID", "z-ai/glm-5.3-flash", "LLM_SUBTASK_PROVIDER_ID", "LLM_SUBTASK_PROVIDER_RR"} {
		if strings.Contains(joined, leak) {
			t.Fatalf("tool env carries %q: %v", leak, got)
		}
	}
}

func TestInspectAndWriteUseSessionCWD(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("hello cwd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tc := &Context{CWD: dir, Desktop: desktoptest.NewLocalDesktop("test", dir), ReadFiles: NewReadFileCache()}
	r := readTool{}.Call(context.Background(), map[string]any{"file_path": "f.txt"}, tc)
	if r.IsError || !strings.Contains(r.Content, "hello cwd") {
		t.Fatalf("read cwd=%q err=%v", r.Content, r.IsError)
	}
	b := bashTool{}.Call(context.Background(), map[string]any{"command": "pwd"}, tc)
	if b.IsError {
		t.Fatal(b.Content)
	}
	w := writeTool{}.Call(context.Background(), map[string]any{"file_path": "f.txt", "content": "x"}, tc)
	if w.IsError {
		t.Fatalf("write in session cwd=%q", w.Content)
	}
}

func TestWriteSkillsPinsBotSkills(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "demo-app")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	tc := &Context{
		CWD:       cwd,
		Desktop:   desktoptest.NewLocalDesktop("test", root),
		ReadFiles: NewReadFileCache(),
		Env:       map[string]string{kernel.KeyMemory: kernel.MemoryPath(root, "b1")},
	}
	w := writeTool{}.Call(context.Background(), map[string]any{
		"file_path": ".autoai/skills/demo/SKILL.md",
		"content":   "---\nname: demo\ndescription: d\n---\n# demo\n",
	}, tc)
	if w.IsError {
		t.Fatal(w.Content)
	}
	want := filepath.Join(root, ".autoai", "bots", "b1", "skills", "demo", "SKILL.md")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("skill should land under bot skills %s: %v (wrote %s)", want, err, w.Content)
	}
	legacy := filepath.Join(root, ".autoai", "skills", "demo", "SKILL.md")
	if _, err := os.Stat(legacy); err == nil {
		t.Fatalf("skill must not land at shared workspace root %s", legacy)
	}
	wrong := filepath.Join(cwd, ".autoai", "skills", "demo", "SKILL.md")
	if _, err := os.Stat(wrong); err == nil {
		t.Fatalf("skill must not land under CWD %s", wrong)
	}
}

// TestAbsolutePathDenied 验证工作区边界拒绝绝对路径。
func TestAbsolutePathAllowed(t *testing.T) {
	t.Parallel()
	other := t.TempDir()
	ref := filepath.Join(other, "reference.md")
	if err := os.WriteFile(ref, []byte("debug reference body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tc := &Context{CWD: t.TempDir(), Desktop: desktoptest.NewLocalDesktop("test", t.TempDir()), ReadFiles: NewReadFileCache()}
	r := readTool{}.Call(context.Background(), map[string]any{"file_path": ref}, tc)
	if !r.IsError {
		t.Fatalf("absolute path should be denied: %q", r.Content)
	}
}

func TestEditRequiresRead(t *testing.T) {
	dir := t.TempDir()
	tc := worktreeContext(dir)
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("aaa"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := editTool{}.Call(ctx, map[string]any{
		"file_path": "f.txt", "old_string": "aaa", "new_string": "bbb",
	}, tc)
	if !e.IsError || !strings.Contains(e.Content, "has not been read") {
		t.Fatalf("edit without read=%q", e.Content)
	}
	w := writeTool{}.Call(ctx, map[string]any{"file_path": "f.txt", "content": "zzz"}, tc)
	if !w.IsError || !strings.Contains(w.Content, "has not been read") {
		t.Fatalf("write without read=%q", w.Content)
	}
}

func TestReadLargeFileRequiresOffset(t *testing.T) {
	dir := t.TempDir()
	tc := worktreeContext(dir)
	path := filepath.Join(dir, "big.txt")
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), maxReadFileBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	r := readTool{}.Call(context.Background(), map[string]any{"file_path": "big.txt"}, tc)
	if !r.IsError || !strings.Contains(r.Content, "exceeds maximum allowed size") {
		t.Fatalf("large read=%q", r.Content)
	}
	ok := readTool{}.Call(context.Background(), map[string]any{"file_path": "big.txt", "offset": 1, "limit": 2}, tc)
	if ok.IsError {
		t.Fatal(ok.Content)
	}
}

func TestPersistIfLargeSkipsRead(t *testing.T) {
	desk := desktoptest.NewLocalDesktop("test", t.TempDir())
	big := strings.Repeat("a", defaultPersistChars+10)
	out := PersistIfLarge(context.Background(), desk, "Bash", "tu1", big)
	if !strings.Contains(out, "persisted-output") || !strings.Contains(out, "tu1.txt") {
		t.Fatalf("persist=%q", out)
	}
	kept := PersistIfLarge(context.Background(), desk, "Read", "tu2", big)
	if kept != big {
		t.Fatal("Read should not persist")
	}
}

func TestBashReadOnlyInput(t *testing.T) {
	t.Parallel()
	b := bashTool{}
	if !b.ReadOnlyInput(map[string]any{"command": "ls -la"}) {
		t.Fatal("ls should be readonly")
	}
	if b.ReadOnlyInput(map[string]any{"command": "rm -rf tmp"}) {
		t.Fatal("rm should not be readonly")
	}
	if !ToolConcurrencySafe(b, map[string]any{"command": "git status"}) {
		t.Fatal("git status may run in parallel")
	}
}

func TestReadSuggestsSimilarFile(t *testing.T) {
	dir := t.TempDir()
	tc := worktreeContext(dir)
	if err := os.WriteFile(filepath.Join(dir, "hello.go"), []byte("package h\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := readTool{}.Call(context.Background(), map[string]any{"file_path": "hello.ts"}, tc)
	if !r.IsError || !strings.Contains(r.Content, "Did you mean hello.go") {
		t.Fatalf("%q", r.Content)
	}
}
