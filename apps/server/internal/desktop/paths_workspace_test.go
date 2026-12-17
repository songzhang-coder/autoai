package desktop

import "testing"

func TestWorkspacePath(t *testing.T) {
	for _, c := range [][3]string{
		{"/home/autoai", ".", "/home/autoai"},
		{"/home/autoai", "a/b", "/home/autoai/a/b"},
		{"/home/autoai", "autoai-plugins/deploy/skills/deploy", "/home/autoai/autoai-plugins/deploy/skills/deploy"},
		{`C:\Users\x\autoai`, "a/b", `C:\Users\x\autoai\a\b`},
		{`C:\Users\x\autoai\`, "a", `C:\Users\x\autoai\a`},
	} {
		if got := WorkspacePath(c[0], c[1]); got != c[2] {
			t.Fatalf("WorkspacePath(%q,%q)=%q want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestWorkspaceRel(t *testing.T) {
	t.Parallel()
	cases := []struct {
		root, in, want string
	}{
		{"", "bot-x", "bot-x"},
		{"", ".", "."},
		{"/home/dev", "bot-x", "bot-x"},
		{"/home/dev", "/home/dev/bot-x", "bot-x"},
		{"/home/dev", "/home/dev/.autoai/bots/x/MEMORY.md", ".autoai/bots/x/MEMORY.md"},
		{"/home/dev", "/home/autoai/bot-x", "bot-x"},
		{"", "/home/autoai/bot-x", "bot-x"},
	}
	for _, c := range cases {
		got, err := WorkspaceRel(c.root, c.in)
		if err != nil || got != c.want {
			t.Fatalf("WorkspaceRel(%q,%q)=(%q,%v) want %q", c.root, c.in, got, err, c.want)
		}
	}
	if _, err := WorkspaceRel("/home/dev", "/etc/passwd"); err == nil {
		t.Fatal("outside workspace must fail")
	}
	if !IsWorkspaceAbs("/home/dev", "/home/dev/bot-x") {
		t.Fatal("device root abs")
	}
	if !IsWorkspaceAbs("/home/dev", "/home/autoai/bot-x") {
		t.Fatal("guest alias abs")
	}
}
