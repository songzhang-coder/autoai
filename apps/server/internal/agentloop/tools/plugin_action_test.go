package tools

import (
	"context"
	"errors"
	"strings"
	"testing"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/plugincontract"
)

func actionTestPkg(name string, actions map[string]plugincontract.RuntimeAction) plugins.Package {
	pkg := plugins.Package{Name: name}
	pkg.Manifest.AutoAI.Runtime.Actions = actions
	return pkg
}

func argv(script string) plugincontract.ActionCommand {
	return plugincontract.ActionCommand{Default: plugincontract.Argv{"bash", script}}
}

func TestInvokeActionRunsDeclaredAction(t *testing.T) {
	t.Parallel()
	var got PluginActionCall
	tc := &Context{
		UserID:         "u1",
		SessionID:      "s1",
		EnabledPlugins: []plugins.Package{actionTestPkg("demo", map[string]plugincontract.RuntimeAction{"list": {Command: argv("scripts/list.sh")}})},
		PluginAction: func(_ context.Context, _, _ string, call PluginActionCall) (map[string]any, error) {
			got = call
			return map[string]any{"items": []any{"a"}}, nil
		},
	}
	out, err := InvokeAction(context.Background(), tc, "demo", "list", map[string]any{"limit": float64(5)})
	if err != nil {
		t.Fatal(err)
	}
	if got.Plugin != "demo" || got.Action != "list" || got.Input["limit"] != float64(5) || out["items"] == nil {
		t.Fatalf("call=%+v out=%v", got, out)
	}
	if _, err := InvokeAction(context.Background(), tc, "demo", "missing", nil); err == nil {
		t.Fatal("undeclared action should fail")
	}
	if _, err := InvokeAction(context.Background(), &Context{}, "demo", "list", nil); err == nil {
		t.Fatal("missing runtime should fail")
	}
}

func TestEmitToolBroadcasts(t *testing.T) {
	t.Parallel()
	var gotEvent, gotMode string
	tc := &Context{EmitEvent: func(_ context.Context, event string, payload map[string]any, mode string) (EventOutcome, error) {
		gotEvent, gotMode = event, mode
		switch event {
		case "file.open":
			return EventOutcome{Result: map[string]any{"opened": payload["file"]}, Delivered: 1}, nil
		case "nobody":
			return EventOutcome{NoSubscriber: true}, nil
		default:
			return EventOutcome{}, errors.New("boom")
		}
	}}
	tool := Find(HostTools(), plugins.EmitTool)
	if tool == nil {
		t.Fatal("Emit missing from host tools")
	}
	res := tool.Call(context.Background(), map[string]any{"event": "file.open", "payload": map[string]any{"file": "a.go"}}, tc)
	if res.IsError || gotEvent != "file.open" || gotMode != kernel.EventRequest || !strings.Contains(res.Content, `"opened":"a.go"`) {
		t.Fatalf("res=%+v event=%q mode=%q", res, gotEvent, gotMode)
	}
	if res := tool.Call(context.Background(), map[string]any{"event": "file.open", "mode": "notify"}, tc); res.IsError || gotMode != kernel.EventNotify {
		t.Fatalf("notify res=%+v mode=%q", res, gotMode)
	}
	for _, input := range []map[string]any{
		{"event": "nobody"},
		{"event": "x"},
		{"event": "file.open", "mode": "later"},
		{},
	} {
		if res := tool.Call(context.Background(), input, tc); !res.IsError {
			t.Fatalf("input %v should fail: %+v", input, res)
		}
	}
	if res := tool.Call(context.Background(), map[string]any{"event": "file.open"}, &Context{}); !res.IsError {
		t.Fatal("missing event bus should fail")
	}
}
