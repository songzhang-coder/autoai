package tools

import (
	"path/filepath"
	"testing"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/agentloop/plugins/plugintest"
)

func loadDesktopLikePlugin(t *testing.T) plugins.Package {
	t.Helper()
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{
		"name":"desktop","version":"1.0.0",
		"mcpServers":"./.mcp.json",
		"autoai":{"apiVersion":"3","runtime":{"actions":{
			"open":{"command":{"default":["bash","./scripts/open.sh"]}}
		}}}
	}`)
	mustWrite(t, filepath.Join(root, ".mcp.json"), `{
		"mcpServers":{"computer":{"type":"http","url":"${AUTOAI_HTTP_ORIGIN}`+plugins.ComputerMCPPath+`"}}
	}`)
	mustWrite(t, filepath.Join(root, "ui.json"), `{
		"apiVersion":"3",
		"views":[{"id":"main","title":"远控","hostEntry":"remote","content":{"entry":"./ui.json"}}]
	}`)
	mustWrite(t, filepath.Join(root, "scripts", "open.sh"), "")
	return plugintest.Load(t, root)
}

func TestCallWithPluginMCPViewDoesNotEmitPluginCall(t *testing.T) {
	t.Parallel()
	pkg := loadDesktopLikePlugin(t)
	var events []PluginCallEvent
	tc := &Context{
		SessionID:      "s1",
		UserID:         "u1",
		EnabledPlugins: []plugins.Package{pkg},
		EmitPluginCall: func(ev PluginCallEvent) { events = append(events, ev) },
	}
	res := CallWithPluginMCPView(tc, plugins.ComputerMCPPath, "OpenUrl", map[string]any{"url": "https://example.com"}, func() Result {
		return Result{Content: `{"ok":true}`}
	})
	if res.IsError {
		t.Fatalf("res=%+v", res)
	}
	if len(events) != 0 {
		t.Fatalf("expected no plugin.call, got %#v", events)
	}
}

func TestCallWithPluginMCPViewRunsWithoutDeclarer(t *testing.T) {
	t.Parallel()
	var emitted bool
	tc := &Context{
		EnabledPlugins: nil,
		EmitPluginCall: func(PluginCallEvent) { emitted = true },
	}
	res := CallWithPluginMCPView(tc, plugins.ComputerMCPPath, "OpenUrl", nil, func() Result {
		return Result{Content: "ok"}
	})
	if res.Content != "ok" {
		t.Fatalf("res=%+v", res)
	}
	if emitted {
		t.Fatal("should not emit plugin.call")
	}
}
