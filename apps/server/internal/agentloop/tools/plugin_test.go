package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/agentloop/plugins/plugintest"
)

func TestOpenUrlTool(t *testing.T) {
	t.Parallel()
	nav := openUrlTool{}.Call(context.Background(), map[string]any{"url": "https://example.com/a"}, &Context{})
	if !nav.IsError || !strings.Contains(nav.Content, "desktop is required") {
		t.Fatalf("OpenUrl without desktop=%q", nav.Content)
	}
	if ToolReadOnly(openUrlTool{}, map[string]any{"url": "https://example.com"}) != false {
		t.Fatal("OpenUrl should not be read-only")
	}
}

func loadActionPlugin(t *testing.T) plugins.Package {
	t.Helper()
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{"name":"demo","version":"1.0.0","autoai":{"apiVersion":"3","runtime":{"actions":{
		"exec":{"command":{"default":["bash","./scripts/exec.sh"]},"view":"cli"},
		"status":{"command":{"default":["bash","./scripts/status.sh"]}}
	}}}}`)
	mustWrite(t, filepath.Join(root, "scripts", "exec.sh"), "")
	mustWrite(t, filepath.Join(root, "scripts", "status.sh"), "")
	mustWrite(t, filepath.Join(root, "ui.json"), `{"apiVersion":"3","views":[{"id":"cli","title":"命令行","content":{"entry":"./ui.json"}}]}`)
	return plugintest.Load(t, root)
}

func TestBoundActionEmitsPluginCallPhases(t *testing.T) {
	t.Parallel()
	var events []PluginCallEvent
	var gotInput map[string]any
	tc := &Context{
		SessionID:      "s1",
		UserID:         "u1",
		ToolUseID:      "toolu_1",
		EnabledPlugins: []plugins.Package{loadActionPlugin(t)},
		PluginAction: func(_ context.Context, _, _ string, call PluginActionCall) (map[string]any, error) {
			gotInput = call.Input
			if call.Progress == nil {
				t.Fatal("bound action must receive a progress sink")
			}
			call.Progress("line 1\n")
			return map[string]any{"exitCode": float64(0)}, nil
		},
		EmitPluginCall: func(ev PluginCallEvent) { events = append(events, ev) },
	}
	out, err := InvokeAction(context.Background(), tc, "demo", "exec", map[string]any{"command": "ls"})
	if err != nil || out["exitCode"] != float64(0) {
		t.Fatalf("out=%v err=%v", out, err)
	}
	if gotInput["command"] != "ls" {
		t.Fatalf("input=%v", gotInput)
	}
	if len(events) != 3 {
		t.Fatalf("events=%+v", events)
	}
	phases := []string{PluginCallStart, PluginCallProgress, PluginCallResult}
	for i, ev := range events {
		if ev.Phase != phases[i] || ev.CallID == "" || ev.CallID != events[0].CallID {
			t.Fatalf("event %d=%+v", i, ev)
		}
		if ev.Plugin != "demo" || ev.Action != "exec" || ev.View != "cli" || ev.ToolUseID != "toolu_1" {
			t.Fatalf("event %d binding=%+v", i, ev)
		}
	}
	if events[0].Input["command"] != "ls" || events[1].Chunk != "line 1\n" || events[2].Output["exitCode"] != float64(0) {
		t.Fatalf("payloads=%+v", events)
	}
}

func TestUnboundActionDoesNotEmit(t *testing.T) {
	t.Parallel()
	emitted := false
	tc := &Context{
		EnabledPlugins: []plugins.Package{loadActionPlugin(t)},
		PluginAction: func(_ context.Context, _, _ string, call PluginActionCall) (map[string]any, error) {
			if call.Progress != nil {
				t.Fatal("unbound action must not get a progress sink")
			}
			return map[string]any{}, nil
		},
		EmitPluginCall: func(PluginCallEvent) { emitted = true },
	}
	if _, err := InvokeAction(context.Background(), tc, "demo", "status", map[string]any{}); err != nil || emitted {
		t.Fatalf("err=%v emitted=%v", err, emitted)
	}
}

func TestToolTypeWithoutViewDoesNotEmitPluginCall(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{"name":"decide","version":"1.0.0","autoai":{"apiVersion":"3","runtime":{"actions":{
		"add":{"command":{"default":["bash","./scripts/add.sh"]},"toolType":"file"}
	}}}}`)
	mustWrite(t, filepath.Join(root, "scripts", "add.sh"), "")
	pkg := plugintest.Load(t, root)
	var emitted bool
	tc := &Context{
		EnabledPlugins: []plugins.Package{pkg},
		PluginAction: func(_ context.Context, _, _ string, _ PluginActionCall) (map[string]any, error) {
			return map[string]any{"form": map[string]any{"items": []any{}}}, nil
		},
		EmitPluginCall: func(PluginCallEvent) { emitted = true },
	}
	if _, err := InvokeAction(context.Background(), tc, "decide", "add", map[string]any{"items": []any{}}); err != nil {
		t.Fatal(err)
	}
	if emitted {
		t.Fatal("toolType without view must not emit plugin.call")
	}
}

func TestBrowserToolsServedByComputerMCP(t *testing.T) {
	t.Parallel()
	if Find(DefaultTools(), "BrowserNavigate") != nil {
		t.Fatal("BrowserNavigate builtin was removed in favor of OpenUrl")
	}
	remote := RemoteTools()
	for _, name := range []string{"OpenUrl", "BrowserObserve", "BrowserAct", "BrowserClose"} {
		if Find(DefaultTools(), name) != nil {
			t.Fatalf("%s is served by computer MCP, not DefaultTools", name)
		}
		if Find(HostTools(), name) != nil {
			t.Fatalf("%s moved off autoai-host; HostTools=%v", name, names(HostTools()))
		}
		if Find(remote, name) == nil {
			t.Fatalf("computer MCP missing %s in %v", name, names(remote))
		}
	}
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
