package sessionenv

import "testing"

func TestWorkDirPrefersCWD(t *testing.T) {
	got := WorkDir(map[string]string{
		"CWD":             "/data/cwd",
		"WS_GIT_WORKTREE": "/data/git",
	})
	if got != "/data/cwd" {
		t.Fatalf("got %q", got)
	}
}

func TestWorkDirIgnoresGitWorktree(t *testing.T) {
	got := WorkDir(map[string]string{"WS_GIT_WORKTREE": "/data/git"})
	if got != "" {
		t.Fatalf("got %q", got)
	}
}
