package tools

import (
	"path/filepath"
	"testing"

	"autoai/agent/internal/kernel"
)

func TestWorkspaceSkillsRel(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in    string
		botID string
		want  string
		ok    bool
	}{
		{".autoai/skills/foo/SKILL.md", "", ".autoai/skills/foo/SKILL.md", true},
		{"./.autoai/skills/foo", "", ".autoai/skills/foo", true},
		{".autoai/skills", "", ".autoai/skills", true},
		{"demo-app/.autoai/skills/bar/SKILL.md", "", ".autoai/skills/bar/SKILL.md", true},
		{"/home/autoai/demo-app/.autoai/skills/x/SKILL.md", "", ".autoai/skills/x/SKILL.md", true},
		{"src/main.go", "", "", false},
		{".autoai/bots/b1/MEMORY.md", "", "", false},
		{".autoai/skills/foo/SKILL.md", "b1", ".autoai/bots/b1/skills/foo/SKILL.md", true},
		{".autoai/skills", "b1", ".autoai/bots/b1/skills", true},
		{".autoai/bots/other/skills/x/SKILL.md", "b1", ".autoai/bots/b1/skills/x/SKILL.md", true},
		{".autoai/bots/b1/skills/ship/SKILL.md", "b1", ".autoai/bots/b1/skills/ship/SKILL.md", true},
	}
	for _, c := range cases {
		got, ok := workspaceSkillsRel(c.in, c.botID)
		if ok != c.ok || got != c.want {
			t.Fatalf("%q bot=%q → (%q,%v), want (%q,%v)", c.in, c.botID, got, ok, c.want, c.ok)
		}
	}
}

func TestResolvePathPinsWorkspaceSkills(t *testing.T) {
	t.Parallel()
	cwd := filepath.Join(string(filepath.Separator), "home", "autoai", "demo-app")
	got, err := resolvePath(cwd, ".autoai/skills/ship/SKILL.md", "")
	if err != nil {
		t.Fatal(err)
	}
	if got != ".autoai/skills/ship/SKILL.md" {
		t.Fatalf("got %q", got)
	}
	pinned, err := resolvePath(cwd, ".autoai/skills/ship/SKILL.md", "b1")
	if err != nil {
		t.Fatal(err)
	}
	if pinned != ".autoai/bots/b1/skills/ship/SKILL.md" {
		t.Fatalf("pinned=%q", pinned)
	}
	other, err := resolvePath(cwd, "readme.md", "b1")
	if err != nil {
		t.Fatal(err)
	}
	if other != filepath.Join(cwd, "readme.md") {
		t.Fatalf("non-skill path=%q", other)
	}
}

func TestResolvePathPinsBotTree(t *testing.T) {
	t.Parallel()
	cwd := filepath.Join(string(filepath.Separator), "home", "dev", "bot-x")
	got, err := resolvePath(cwd, ".autoai/bots/x/MEMORY.md", "x")
	if err != nil {
		t.Fatal(err)
	}
	if got != ".autoai/bots/x/MEMORY.md" {
		t.Fatalf("memory under bot cwd=%q", got)
	}
	abs, err := resolvePath(cwd, "/home/dev/.autoai/bots/x/MEMORY.md", "x")
	if err != nil {
		t.Fatal(err)
	}
	if abs != ".autoai/bots/x/MEMORY.md" {
		t.Fatalf("abs memory pin=%q", abs)
	}
	nested, err := resolvePath(cwd, "bot-x/.autoai/bots/x/notes.md", "x")
	if err != nil {
		t.Fatal(err)
	}
	if nested != ".autoai/bots/x/notes.md" {
		t.Fatalf("nested bot tree=%q", nested)
	}
}

func TestResolveReadPathPinsWorkspaceSkills(t *testing.T) {
	t.Parallel()
	tc := &Context{
		CWD: filepath.Join(string(filepath.Separator), "home", "autoai", "demo-app"),
		Env: map[string]string{kernel.KeyMemory: kernel.MemoryPath("/home/autoai", "b1")},
	}
	got, fail := resolveReadPath(tc, ".autoai/skills/a/SKILL.md")
	if fail.IsError {
		t.Fatal(fail.Content)
	}
	if got != ".autoai/bots/b1/skills/a/SKILL.md" {
		t.Fatalf("got %q", got)
	}
}
