package kernel

import (
	"context"
	"path"
	"testing"

	"autoai/agent/internal/desktop/desktoptest"
)

func TestAppendWorkspaceSkillsSkipsReservedAndDupes(t *testing.T) {
	t.Parallel()
	skillsRoot := ".autoai/bots/b1/skills"
	base := []RuntimeSkill{
		{Name: "plugin", Description: "p", Dir: ".autoai/skills/plugin", Path: "/ws/.autoai/skills/plugin"},
		{Name: "deploy", Description: "from plugin", Dir: "autoai-plugins/x/skills/deploy", Path: "/ws/autoai-plugins/x/skills/deploy"},
	}
	got := AppendWorkspaceSkills(base, "/ws", skillsRoot, []RuntimeSkill{
		{Name: "plugin", Description: "user override"},
		{Name: "deploy", Description: "dup"},
		{Name: "my-flow", Description: "do the flow"},
	})
	if len(got) != 3 || got[2].Name != "my-flow" || got[2].Dir != path.Join(skillsRoot, "my-flow") {
		t.Fatalf("got=%+v", got)
	}
	if got[2].Path != "/ws/.autoai/bots/b1/skills/my-flow" {
		t.Fatalf("path=%q", got[2].Path)
	}
}

func TestDiscoverWorkspaceSkills(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	desk := desktoptest.NewLocalDesktop("test", root)
	ctx := context.Background()
	skillsRoot := ".autoai/bots/b1/skills"
	if err := desk.Mkdir(ctx, skillsRoot+"/plugin"); err != nil {
		t.Fatal(err)
	}
	if err := desk.Write(ctx, skillsRoot+"/plugin/SKILL.md", []byte("---\ndescription: platform\n---\n")); err != nil {
		t.Fatal(err)
	}
	if err := desk.Mkdir(ctx, skillsRoot+"/ship-it"); err != nil {
		t.Fatal(err)
	}
	if err := desk.Write(ctx, skillsRoot+"/ship-it/SKILL.md", []byte("---\ndescription: Ship the build to staging.\n---\n# ship\n")); err != nil {
		t.Fatal(err)
	}
	// 工作区根旧路径有技能也不应被发现。
	if err := desk.Mkdir(ctx, ".autoai/skills/legacy"); err != nil {
		t.Fatal(err)
	}
	if err := desk.Write(ctx, ".autoai/skills/legacy/SKILL.md", []byte("---\ndescription: legacy shared\n---\n")); err != nil {
		t.Fatal(err)
	}
	got := DiscoverWorkspaceSkills(ctx, desk, "/abs/ws", skillsRoot)
	if len(got) != 1 || got[0].Name != "ship-it" || got[0].Description != "Ship the build to staging." {
		t.Fatalf("got=%+v", got)
	}
	if got[0].Dir != skillsRoot+"/ship-it" || got[0].Path != "/abs/ws/"+skillsRoot+"/ship-it" {
		t.Fatalf("paths=%+v", got[0])
	}
	if DiscoverWorkspaceSkills(ctx, desk, "/abs/ws", "") != nil {
		t.Fatal("empty skills root must discover nothing")
	}
}

func TestBotSkillsRel(t *testing.T) {
	t.Parallel()
	if BotSkillsRel("b1") != ".autoai/bots/b1/skills" {
		t.Fatalf("rel=%q", BotSkillsRel("b1"))
	}
	if BotSkillsRel("") != "" || BotSkillsRel("../x") != "" || BotSkillsRel("a/b") != "" {
		t.Fatal("invalid bot id must be empty")
	}
}

func TestBotAgentsRel(t *testing.T) {
	t.Parallel()
	if BotAgentsRel("b1") != "bot-b1/AGENTS.md" {
		t.Fatalf("rel=%q", BotAgentsRel("b1"))
	}
	if BotAgentsRel("") != "" || BotAgentsRel("a/b") != "" {
		t.Fatal("invalid bot id must be empty")
	}
}
