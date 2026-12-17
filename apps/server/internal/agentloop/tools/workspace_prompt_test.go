package tools

import (
	"strings"
	"testing"
)

func TestFormatEnvironmentsPrompt(t *testing.T) {
	t.Parallel()
	got := FormatEnvironmentsPrompt(map[string]string{
		"WS_WORKSPACE_DEVICE":       "rt-a",
		"WS_WORKSPACE_DEVICE_LABEL": "云桌面",
	}, []TerminalInfo{
		{ID: "rt-a", Label: "云桌面", Online: true, Capabilities: []string{"rc2"}},
		{ID: "rt-b", DisplayName: "linux开发环境", Online: false},
	})
	for _, want := range []string{
		"# Working environments",
		"Session-bound workspace: 云桌面 (id=rt-a)",
		"rt-b · linux开发环境",
		"deviceId",
		"← session-bound",
		"ListTerminals for live online/caps",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	for _, bad := range []string{" · online", " · offline", "caps="} {
		if strings.Contains(got, bad) {
			t.Fatalf("volatile field %q must not appear in prompt cache prefix:\n%s", bad, got)
		}
	}
}

func TestFormatEnvironmentsPromptMarksRemoteDebug(t *testing.T) {
	t.Parallel()
	got := FormatEnvironmentsPrompt(map[string]string{
		"WS_WORKSPACE_DEVICE":       "rt-linux",
		"WS_WORKSPACE_DEVICE_LABEL": "云桌面",
	}, []TerminalInfo{
		{ID: "rt-linux", Label: "云桌面", WorkspaceOk: true},
		{ID: "rt-and", Label: "Android", WorkspaceOk: false, Capabilities: []string{"rc2"}},
	})
	if !strings.Contains(got, "rt-and · Android · remote debug") {
		t.Fatalf("android should be marked remote debug:\n%s", got)
	}
	if strings.Contains(got, "rt-linux · 云桌面 · remote debug") {
		t.Fatalf("workspace must not be marked remote debug:\n%s", got)
	}
}
