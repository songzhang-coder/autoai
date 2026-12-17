package tools

import (
	"context"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"autoai/agent/internal/agentloop/plugins/plugintest"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/desktop/desktoptest"
)

// writeSkill 在工作空间 ws 的 autoai-plugins/<plugin>/skills/<skill>/ 下写技能目录，返回会话里的技能条目。
// Path 是终端上的绝对路径：Linux 工作空间根为 /home/autoai。
func writeSkill(t *testing.T, ws, plugin, skill string, files map[string]string) SkillRef {
	t.Helper()
	dir := path.Join("autoai-plugins", plugin, "skills", skill)
	out := map[string]string{}
	for rel, body := range files {
		out[path.Join(dir, rel)] = body
	}
	plugintest.Write(t, ws, out)
	return SkillRef{Name: skill, Dir: dir, Path: desktop.WorkspacePath("/home/autoai", dir)}
}

func TestLoadSkillReadsWorkspace(t *testing.T) {
	ws := t.TempDir()
	ref := writeSkill(t, ws, "debug", "debug", map[string]string{"SKILL.md": "# Debug\nstage 1"})
	loaded, err := LoadSkill(context.Background(), desktoptest.NewLocalDesktop("u", ws), []SkillRef{ref}, "debug")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(loaded.Content, "stage 1") || loaded.Path != "/home/autoai/autoai-plugins/debug/skills/debug/SKILL.md" {
		t.Fatalf("loaded=%+v", loaded)
	}
	prompt := FormatSkillPrompt(loaded, "https://x")
	if !strings.Contains(prompt, "Base directory for this skill: /home/autoai/autoai-plugins/debug/skills/debug") {
		t.Fatalf("prompt=%s", prompt)
	}
	if !strings.Contains(prompt, "Arguments:\nhttps://x") {
		t.Fatalf("prompt args=%s", prompt)
	}
}

func TestFormatSkillPromptLoadsWholeDirectory(t *testing.T) {
	ws := t.TempDir()
	ref := writeSkill(t, ws, "deploy", "deploy", map[string]string{
		"SKILL.md":            "# Deploy\nrun scripts/deploy_exec.sh\n",
		"reference.md":        "# Reference\nssh tunnel notes\n",
		"scripts/deploy.sh":   "#!/usr/bin/env bash\necho hi\n",
		"scripts/big_tool.py": strings.Repeat("x", skillInlineMaxFileBytes+1),
		"scripts/blob.bin":    "PK\x03\x04\x00bin",
	})
	loaded, err := LoadSkill(context.Background(), desktoptest.NewLocalDesktop("u", ws), []SkillRef{ref}, "deploy")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Files) != 5 {
		t.Fatalf("files=%+v want 5 entries", loaded.Files)
	}
	dir := "/home/autoai/autoai-plugins/deploy/skills/deploy"
	if loaded.Dir != dir {
		t.Fatalf("dir=%q want %q", loaded.Dir, dir)
	}

	prompt := FormatSkillPrompt(loaded, "")
	if !strings.Contains(prompt, "run scripts/deploy_exec.sh") {
		t.Fatalf("entry doc missing:\n%s", prompt)
	}
	for _, want := range []string{
		"Skill files (relative to the base directory above):",
		"- SKILL.md (",
		"- reference.md (",
		"- scripts/deploy.sh (",
		"- scripts/big_tool.py (",
		"- scripts/blob.bin (",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
	if !strings.Contains(prompt, "--- scripts/deploy.sh ---\n#!/usr/bin/env bash\necho hi") {
		t.Fatalf("script body not inlined:\n%s", prompt)
	}
	if !strings.Contains(prompt, "--- reference.md ---\n# Reference") {
		t.Fatalf("reference body not inlined:\n%s", prompt)
	}
	if !strings.Contains(prompt, dir+"/scripts/big_tool.py when needed") {
		t.Fatalf("oversized file must fall back to its absolute path:\n%s", prompt)
	}
	if !strings.Contains(prompt, dir+"/scripts/blob.bin when needed") {
		t.Fatalf("binary file must fall back to its absolute path:\n%s", prompt)
	}
	if strings.Contains(prompt, strings.Repeat("x", 64)) {
		t.Fatalf("oversized file body leaked into the prompt:\n%s", prompt)
	}
}

func TestLoadSkillWindowsTerminalPaths(t *testing.T) {
	ws := t.TempDir()
	ref := writeSkill(t, ws, "git", "git", map[string]string{"SKILL.md": "# Git\n", "scripts/big.py": strings.Repeat("x", skillInlineMaxFileBytes+1)})
	ref.Path = desktop.WorkspacePath(`C:\Users\alice\autoai`, ref.Dir)
	loaded, err := LoadSkill(context.Background(), desktoptest.NewLocalDesktop("u", ws), []SkillRef{ref}, "git")
	if err != nil {
		t.Fatal(err)
	}
	want := `C:\Users\alice\autoai\autoai-plugins\git\skills\git\scripts\big.py when needed`
	if prompt := FormatSkillPrompt(loaded, ""); !strings.Contains(prompt, want) {
		t.Fatalf("prompt must use terminal paths:\n%s", prompt)
	}
}

func TestFormatSkillPromptKeepsArgsAfterFileList(t *testing.T) {
	ws := t.TempDir()
	ref := writeSkill(t, ws, "git", "git", map[string]string{
		"SKILL.md":       "# Git\n",
		"reference.md":   "# Notes\n",
		"scripts/run.sh": "echo run\n",
	})
	loaded, err := LoadSkill(context.Background(), desktoptest.NewLocalDesktop("u", ws), []SkillRef{ref}, "git")
	if err != nil {
		t.Fatal(err)
	}
	prompt := FormatSkillPrompt(loaded, "repo=auto_a")
	if !strings.HasSuffix(prompt, "Arguments:\nrepo=auto_a") {
		t.Fatalf("args must stay last:\n%s", prompt)
	}
	if strings.Index(prompt, "Skill files (") > strings.Index(prompt, "Arguments:") {
		t.Fatalf("file list must come before arguments:\n%s", prompt)
	}
}

func TestLoadSkillMissing(t *testing.T) {
	ws := t.TempDir()
	desk := desktoptest.NewLocalDesktop("u", ws)
	if _, err := LoadSkill(context.Background(), desk, nil, "debug"); err == nil {
		t.Fatal("expected missing skill")
	}
	ref := SkillRef{Name: "gone", Dir: "autoai-plugins/x/skills/gone", Path: filepath.Join(ws, "autoai-plugins/x/skills/gone")}
	if _, err := LoadSkill(context.Background(), desk, []SkillRef{ref}, "gone"); err == nil {
		t.Fatal("expected error when SKILL.md is absent in the workspace")
	}
	if _, err := LoadSkill(context.Background(), nil, []SkillRef{ref}, "gone"); err == nil {
		t.Fatal("expected error without a workspace")
	}
}
