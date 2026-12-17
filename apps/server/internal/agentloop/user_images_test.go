package agentloop

import "testing"

func TestWorkspaceImageMentions(t *testing.T) {
	t.Parallel()
	got := workspaceImageMentions(`看看 @workspace/paste-abc.png 和 @"workspace/my shot.jpg" 以及 @workspace/notes.txt`)
	want := map[string]bool{"paste-abc.png": true, "my shot.jpg": true}
	if len(got) != 2 {
		t.Fatalf("got %#v", got)
	}
	for _, p := range got {
		if !want[p] {
			t.Fatalf("unexpected %#v in %#v", p, got)
		}
	}
}

func TestIsImageRelPath(t *testing.T) {
	t.Parallel()
	if !isImageRelPath("a/b.PNG") || isImageRelPath("a.txt") {
		t.Fatal("ext check")
	}
}

func TestWorkspaceImageReadPaths(t *testing.T) {
	t.Parallel()
	// 新口径：工作区根相对路径，CWD 为「.」时只试原路径。
	got := workspaceImageReadPaths(".", "bot-ffb1/paste-a.png")
	if len(got) != 1 || got[0] != "bot-ffb1/paste-a.png" {
		t.Fatalf("root path with cwd=. got %#v", got)
	}
	// 旧粘贴只回文件名：在有效 CWD 下再拼一次。
	got = workspaceImageReadPaths("bot-ffb1", "paste-a.png")
	if len(got) != 2 || got[0] != "paste-a.png" || got[1] != "bot-ffb1/paste-a.png" {
		t.Fatalf("basename fallback got %#v", got)
	}
}
