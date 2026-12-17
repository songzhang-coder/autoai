package tools

import (
	"strings"
	"testing"
)

func TestDefaultToolsExcludeEnsureGitWorkspace(t *testing.T) {
	t.Parallel()
	list := DefaultTools()
	if Find(list, "EnsureGitWorkspace") != nil {
		t.Fatal("session tools must not include EnsureGitWorkspace")
	}
	if Find(list, "EnterPlanMode") != nil || Find(list, "ExitPlanMode") != nil {
		t.Fatal("plan mode tools must be removed")
	}
	if Find(list, "Bash") == nil {
		t.Fatal("other tools should remain")
	}
}

func TestBotToolsSchedulerCatalog(t *testing.T) {
	t.Parallel()
	list := BotTools()
	for _, name := range []string{"Read", "Write", "Edit", "Glob", "Grep", "Skill"} {
		if Find(list, name) == nil {
			t.Fatalf("BotTools missing %s in %v", name, names(list))
		}
	}
	for _, name := range []string{"Bash", "WebFetch", "NotebookEdit"} {
		if Find(list, name) != nil {
			t.Fatalf("BotTools must not include %s", name)
		}
	}
}

func TestHostToolsCatalog(t *testing.T) {
	t.Parallel()
	if Find(DefaultTools(), "OpenUrl") != nil {
		t.Fatal("OpenUrl is served by computer MCP, not DefaultTools")
	}
	list := HostTools()
	if strings.Join(names(list), ",") != "Emit,Reply" {
		t.Fatalf("HostTools()=%v", names(list))
	}
	remote := RemoteTools()
	for _, name := range []string{"ListTerminals", "OpenUrl", "BrowserObserve", "BrowserAct", "BrowserClose", "ComputerListApps"} {
		if Find(remote, name) == nil {
			t.Fatalf("computer MCP missing %s in %v", name, names(remote))
		}
	}
	for _, name := range []string{"DesktopActionSave", "DesktopActionList", "DesktopActionRun", "DesktopActionDrop"} {
		if Find(remote, name) != nil {
			t.Fatalf("DesktopAction* must be removed, still have %s", name)
		}
	}
	session := SessionTools()
	for _, name := range []string{"ListSessions", "CreateSession", "ViewSession", "PromptSession", "WakeSession", "AppendSession"} {
		if Find(session, name) == nil {
			t.Fatalf("session MCP missing %s in %v", name, names(session))
		}
	}
}

func TestFilterRemoteByCaps(t *testing.T) {
	t.Parallel()
	all := RemoteTools()
	empty := FilterRemoteByCaps(all, nil)
	if Find(empty, "ListTerminals") == nil || Find(empty, "ComputerListApps") != nil {
		t.Fatalf("empty caps should keep ListTerminals only among remotes, got %v", names(empty))
	}
	headless := FilterRemoteByCaps(all, []string{"exec", "fs", "pty"})
	if Find(headless, "ListTerminals") == nil || Find(headless, "ComputerListApps") != nil || Find(headless, "OpenUrl") != nil {
		t.Fatalf("headless should keep ListTerminals, got %v", names(headless))
	}
	rcOnly := FilterRemoteByCaps(all, []string{"rc2"})
	if Find(rcOnly, "ListTerminals") == nil || Find(rcOnly, "ComputerListApps") == nil || Find(rcOnly, "OpenUrl") != nil {
		t.Fatalf("rc2-only=%v", names(rcOnly))
	}
	full := FilterRemoteByCaps(all, []string{"rc2", "cdp"})
	for _, name := range []string{"ListTerminals", "OpenUrl", "BrowserObserve", "ComputerListApps"} {
		if Find(full, name) == nil {
			t.Fatalf("rc2+cdp missing %s in %v", name, names(full))
		}
	}
}

func names(list []Tool) []string {
	out := make([]string, 0, len(list))
	for _, t := range list {
		out = append(out, t.Name())
	}
	return out
}
