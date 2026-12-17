package agentloop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/desktop/desktoptest"
	"autoai/agent/internal/kernel"
)

func TestBuildSystemPromptHasWorkingDirectory(t *testing.T) {
	t.Parallel()
	got := buildSystemPrompt("", "/tmp/session-cwd", workspaceFacts{}, MemoryDoc{}, nil, map[string]string{}, nil, nil)
	if !strings.Contains(got, "Working directory: /tmp/session-cwd") {
		t.Fatalf("prompt missing working directory:\n%s", got)
	}
	if strings.Contains(got, "EnsureGitWorkspace") || strings.Contains(got, "git worktree") {
		t.Fatalf("session prompt must not instruct Host git:\n%s", got)
	}
}

func TestBuildSystemPromptListsWorkingEnvironments(t *testing.T) {
	t.Parallel()
	env := map[string]string{
		"WS_WORKSPACE_DEVICE":       "rt-bound",
		"WS_WORKSPACE_DEVICE_LABEL": "云桌面",
	}
	list := []tools.TerminalInfo{
		{ID: "rt-bound", Label: "云桌面", Online: true, Capabilities: []string{"rc2", "cdp"}},
		{ID: "rt-linux", Label: "linux开发环境", Online: true, Capabilities: []string{"exec", "fs", "pty"}},
		{ID: "rt-mac", Label: "mac工作环境", Online: false, Capabilities: []string{"rc2"}},
	}
	got := buildSystemPrompt("", "/tmp/cwd", workspaceFacts{}, MemoryDoc{}, nil, env, nil, list)
	for _, want := range []string{
		"# Working environments",
		"Session-bound workspace: 云桌面 (id=rt-bound)",
		"rt-linux · linux开发环境",
		"rt-mac · mac工作环境",
		"deviceId",
		"← session-bound",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("prompt missing %q:\n%s", want, got)
		}
	}
	for _, bad := range []string{" · online", " · offline", "caps="} {
		if strings.Contains(got, bad) {
			t.Fatalf("volatile field %q must not appear in system prompt:\n%s", bad, got)
		}
	}
}

func TestBuildSystemPromptCarriesAgentGuidance(t *testing.T) {
	t.Parallel()
	got := buildSystemPrompt("", "/tmp/session-cwd", workspaceFacts{}, MemoryDoc{}, tools.DefaultTools(), map[string]string{}, nil, nil)
	for _, want := range []string{
		"# Working style",
		"# Task flow",
		"# Using tools",
		"# Editing files",
		"# Environment",
		"# Working environments",
		"Today: ",
		"Include a short reason on each tool_use",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("prompt missing %q:\n%s", want, got)
		}
	}
	if len(got) < 1500 {
		t.Fatalf("baseline agent guidance is too thin: %d chars", len(got))
	}
}

func TestBuildSystemPromptAppendsSessionRules(t *testing.T) {
	t.Parallel()
	got := buildSystemPrompt("Ship small diffs.", "/tmp/session-cwd", workspaceFacts{}, MemoryDoc{}, nil, map[string]string{}, nil, nil)
	if !strings.Contains(got, "# Session rules") || !strings.Contains(got, "Ship small diffs.") {
		t.Fatalf("session rules missing:\n%s", got)
	}
	if !strings.Contains(got, "# Task flow") {
		t.Fatalf("baseline guidance must survive a session prompt:\n%s", got)
	}
}

func TestParseGitBranchHeader(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"## dev-1000...origin/dev-1000": "dev-1000",
		"## main":                       "main",
		"## HEAD (no branch)":           "HEAD",
		"## No commits yet on master":   "master",
		"## Initial commit on dev-9":    "dev-9",
		"":                              "",
	}
	for line, want := range cases {
		if got := parseGitBranchHeader(line); got != want {
			t.Fatalf("parseGitBranchHeader(%q)=%q want %q", line, got, want)
		}
	}
}

func TestBuildSystemPromptOmitsEnsureGitWorkspace(t *testing.T) {
	t.Parallel()
	got := buildSystemPrompt("", "/tmp/cwd", workspaceFacts{}, MemoryDoc{}, tools.DefaultTools(), map[string]string{
		"WS_GIT_REPO_ID": "repo-1",
		"WS_GIT_BRANCH":  "dev-1000",
		"CWD":            "/tmp/cwd",
	}, nil, nil)
	if strings.Contains(got, "EnsureGitWorkspace") {
		t.Fatalf("default tools must not expose EnsureGitWorkspace:\n%s", got)
	}
}

func TestBuildSystemPromptInjectsAgentsMd(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("use tabs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("claude only"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AUTOAI.md"), []byte("autoai only"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := buildSystemPrompt("", dir, collectWorkspaceFacts(desktoptest.NewLocalDesktop("test", dir), "."), MemoryDoc{}, nil, map[string]string{
		"WS_GIT_REPO_ID":  "repo-1",
		"CWD":             dir,
		"WS_GIT_WORKTREE": dir,
	}, nil, nil)
	if !strings.Contains(got, "# AGENTS.md") || !strings.Contains(got, "use tabs") {
		t.Fatalf("missing AGENTS.md:\n%s", got)
	}
	if strings.Contains(got, "CLAUDE.md") || strings.Contains(got, "claude only") {
		t.Fatalf("CLAUDE.md should not be injected:\n%s", got)
	}
	if strings.Contains(got, "AUTOAI.md") || strings.Contains(got, "autoai only") {
		t.Fatalf("AUTOAI.md should not be injected:\n%s", got)
	}
}

func TestCollectWorkspaceFactsReadsBotHomeAgents(t *testing.T) {
	root := t.TempDir()
	desk := desktoptest.NewLocalDesktop("test", root)
	ctx := context.Background()
	if err := desk.Mkdir(ctx, "bot-b1"); err != nil {
		t.Fatal(err)
	}
	if err := desk.Write(ctx, "bot-b1/AGENTS.md", []byte("standing home")); err != nil {
		t.Fatal(err)
	}
	facts := collectWorkspaceFacts(desk, "bot-b1")
	if len(facts.docs) != 1 {
		t.Fatalf("docs=%+v", facts.docs)
	}
	got := buildSystemPrompt("", "bot-b1", facts, MemoryDoc{}, nil, nil, nil, nil)
	if !strings.Contains(got, "standing home") {
		t.Fatalf("missing bot home agents:\n%s", got)
	}
}

func TestBuildSystemPromptSectionOverrides(t *testing.T) {
	t.Parallel()
	env := map[string]string{
		kernel.KeyPromptBaseline:     "CUSTOM_BASELINE_ONLY",
		kernel.KeyPromptSessionRules: "Ship small diffs.",
		kernel.KeyPromptEnvironment:  "Prefer tabs.",
		kernel.KeyPromptSkillsNote:   "Load deploy first.",
		kernel.KeyPromptToolsNote:    "Prefer Read.",
	}
	got := buildSystemPrompt(
		"Session environment:\nCWD=/tmp/session-cwd",
		"/tmp/session-cwd",
		workspaceFacts{},
		MemoryDoc{},
		tools.DefaultTools(),
		env,
		[]kernel.RuntimeSkill{{Name: "deploy", Description: "Deploy apps"}},
		nil,
	)
	if !strings.HasPrefix(strings.TrimSpace(got), "CUSTOM_BASELINE_ONLY") {
		t.Fatalf("baseline not replaced:\n%s", got)
	}
	if strings.Contains(got, "# Working style") {
		t.Fatalf("default baseline must be gone:\n%s", got)
	}
	if !strings.Contains(got, "# Session rules\nShip small diffs.\n\nSession environment:\nCWD=/tmp/session-cwd") {
		t.Fatalf("session rules replace+append failed:\n%s", got)
	}
	if !strings.Contains(got, "Prefer tabs.") || !strings.Contains(got, "# Environment") {
		t.Fatalf("environment note missing:\n%s", got)
	}
	if !strings.Contains(got, "- deploy: Deploy apps") || !strings.Contains(got, "Load deploy first.") {
		t.Fatalf("skills note missing:\n%s", got)
	}
	if !strings.Contains(got, "Prefer Read.") {
		t.Fatalf("tools note missing:\n%s", got)
	}
	for _, key := range kernel.PromptSectionKeys {
		if strings.Contains(got, key+"=") {
			t.Fatalf("prompt section key leaked as KEY=value: %s\n%s", key, got)
		}
	}
}

func TestBuildSystemPromptInjectsMemory(t *testing.T) {
	t.Parallel()
	got := buildSystemPrompt("", "/tmp/repo", workspaceFacts{docs: []tools.ReadFileEntry{{
		Path: "AGENTS.md", Content: "use bun",
	}}}, MemoryDoc{Path: "/home/autoai/.autoai/bots/b1/MEMORY.md", Content: "prefer short replies"}, nil, map[string]string{}, nil, nil)
	if !strings.Contains(got, "# AGENTS.md") || !strings.Contains(got, "use bun") {
		t.Fatalf("AGENTS.md missing:\n%s", got)
	}
	if !strings.Contains(got, "## Notes\nPath: /home/autoai/.autoai/bots/b1/MEMORY.md") {
		t.Fatalf("notes path missing:\n%s", got)
	}
	if !strings.Contains(got, "prefer short replies") {
		t.Fatalf("memory body missing:\n%s", got)
	}
}

func TestBuildSystemPromptOmitsMemoryWithoutPath(t *testing.T) {
	t.Parallel()
	got := buildSystemPrompt("", "/tmp/cwd", workspaceFacts{}, MemoryDoc{}, nil, map[string]string{}, nil, nil)
	if strings.Contains(got, "# Memory") {
		t.Fatalf("empty memory must stay out:\n%s", got)
	}
}

func TestInspectSystemSectionsIncludesMemory(t *testing.T) {
	t.Parallel()
	env := map[string]string{kernel.KeyMemory: "/home/autoai/.autoai/bots/b1/MEMORY.md"}
	got := inspectSystemSections("", "/tmp/cwd", workspaceFacts{}, MemoryDoc{
		Path:    env[kernel.KeyMemory],
		Content: "prefer bun",
	}, env, nil, nil)
	var mem *SystemSection
	for i := range got {
		if got[i].ID == "memory" {
			mem = &got[i]
		}
	}
	if mem == nil || !strings.Contains(mem.Body, "Path: /home/autoai/.autoai/bots/b1/MEMORY.md") || !strings.Contains(mem.Body, "prefer bun") {
		t.Fatalf("sections=%+v", got)
	}
}

// TestCollectBotMemoryKeepsWorkingSections 分层后台账与常驻章节都在，归档只留索引。
func TestCollectBotMemoryKeepsWorkingSections(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	memPath := filepath.Join(dir, "MEMORY.md")
	body := "# Index\n- 入口\n\n" +
		"## 用户偏好\n- 回复要短\n\n" +
		"## 待用户定\n- #112 内置检测规则\n\n" +
		"## 每日早报\n- AI 新闻：很久以前的一条\n"
	if err := os.WriteFile(memPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := collectBotMemory(desktoptest.NewLocalDesktop("test", dir), memPath)
	for _, want := range []string{"回复要短", "#112 内置检测规则"} {
		if !strings.Contains(doc.Content, want) {
			t.Fatalf("missing %q in layered memory:\n%s", want, doc.Content)
		}
	}
	if strings.Contains(doc.Content, "很久以前的一条") {
		t.Fatalf("archive body must stay out:\n%s", doc.Content)
	}
	if !doc.Partial {
		t.Fatal("archive demoted, write-back must ask for a read")
	}
	if !strings.Contains(doc.Content, "## 归档（按需读取）") {
		t.Fatalf("archive index missing:\n%s", doc.Content)
	}
}
