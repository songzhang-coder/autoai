package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"autoai/agent/internal/desktop"
	"autoai/agent/internal/desktop/desktoptest"
)

// computerStub 只覆盖 ComputerAction / Caps / DeviceID，其余走本机 localDesktop。
type computerStub struct {
	desktop.Desktop
	deviceID    string
	caps       []string
	lastAction string
	lastArgs   map[string]any
	res        map[string]any
	err        error
}

func (c *computerStub) DeviceID() string {
	if id := strings.TrimSpace(c.deviceID); id != "" {
		return id
	}
	return "rt-session00000001"
}

func (c *computerStub) Capabilities() []string {
	if len(c.caps) > 0 {
		return c.caps
	}
	return []string{desktop.RCProtocol, "cdp", "exec", "fs"}
}

func (c *computerStub) ComputerAction(_ context.Context, action string, args map[string]any) (map[string]any, error) {
	c.lastAction = action
	c.lastArgs = args
	if c.err != nil {
		return nil, c.err
	}
	return c.res, nil
}

func TestComputerToolsCatalog(t *testing.T) {
	t.Parallel()
	list := ComputerTools()
	want := []string{"ComputerListApps", "ComputerGetState", "ComputerAct"}
	if got := names(list); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("ComputerTools()=%v want %v", got, want)
	}
	for _, tool := range list {
		if tool.ConcurrencySafe() {
			t.Fatalf("%s must be serial", tool.Name())
		}
	}
	raw, err := json.Marshal(Find(list, "ComputerAct").InputSchema())
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	if !strings.Contains(s, `"const":"click"`) || !strings.Contains(s, "screenshotWidth") {
		t.Fatalf("ComputerAct schema missing click x,y: %s", s)
	}
	if !strings.Contains(s, "Back") {
		t.Fatalf("ComputerAct schema missing Back key: %s", s)
	}
}

func TestComputerCallListAppsViaRuntimeRPC(t *testing.T) {
	t.Parallel()
	stub := &computerStub{
		Desktop: desktoptest.NewLocalDesktop("u", t.TempDir()),
		res: map[string]any{
			"ok": true,
			"result": map[string]any{
				"apps": []any{
					map[string]any{"bundleId": "desktop", "name": "desktop"},
					map[string]any{"bundleId": "1", "name": "Terminal"},
				},
			},
		},
	}
	tc := &Context{Desktop: stub}
	tool := Find(ComputerTools(), "ComputerListApps")
	if tool == nil {
		t.Fatal("ComputerListApps missing")
	}
	out := tool.Call(context.Background(), map[string]any{}, tc)
	if out.IsError {
		t.Fatalf("error: %s", out.Content)
	}
	if stub.lastAction != "listApps" {
		t.Fatalf("action=%q want listApps", stub.lastAction)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(out.Content), &body); err != nil {
		t.Fatal(err)
	}
	apps, _ := body["apps"].([]any)
	if len(apps) != 2 {
		t.Fatalf("apps=%v", body["apps"])
	}
}

func TestComputerCallGetStateImages(t *testing.T) {
	t.Parallel()
	stub := &computerStub{
		Desktop: desktoptest.NewLocalDesktop("u", t.TempDir()),
		res: map[string]any{
			"ok": true,
			"result": map[string]any{
				"text":    "mode=ax\n[e1] frame",
				"message": "accessibility tree + screenshot; use elementIndex in ComputerAct",
			},
			"images": []any{
				map[string]any{"mime": "image/jpeg", "base64": "abc"},
			},
		},
	}
	tool := Find(ComputerTools(), "ComputerGetState")
	out := tool.Call(context.Background(), map[string]any{"app": "desktop"}, &Context{Desktop: stub})
	if out.IsError {
		t.Fatalf("error: %s", out.Content)
	}
	if stub.lastAction != "getState" || stringFromAny(stub.lastArgs["app"]) != "desktop" {
		t.Fatalf("action=%q args=%v", stub.lastAction, stub.lastArgs)
	}
	if len(out.Images) != 1 || out.Images[0].Base64 != "abc" {
		t.Fatalf("images=%v", out.Images)
	}
	if !strings.Contains(out.Content, "[e1]") {
		t.Fatalf("content=%s", out.Content)
	}
}

func TestComputerCallActFailedKeepsChecklist(t *testing.T) {
	t.Parallel()
	stub := &computerStub{
		Desktop: desktoptest.NewLocalDesktop("u", t.TempDir()),
		res: map[string]any{
			"ok": false,
			"result": map[string]any{
				"acted": false,
				"checklist": []any{
					map[string]any{"i": 0, "action": "click", "done": false, "error": "off screen"},
				},
			},
		},
	}
	tool := Find(ComputerTools(), "ComputerAct")
	out := tool.Call(context.Background(), map[string]any{
		"app": "desktop",
		"steps": []any{
			map[string]any{"action": "click", "elementIndex": "e1"},
		},
	}, &Context{Desktop: stub})
	if !out.IsError {
		t.Fatal("expected tool error when acted=false")
	}
	if !strings.Contains(out.Content, "checklist") || !strings.Contains(out.Content, "off screen") {
		t.Fatalf("content=%s", out.Content)
	}
}

func TestComputerCallTransportError(t *testing.T) {
	t.Parallel()
	stub := &computerStub{
		Desktop: desktoptest.NewLocalDesktop("u", t.TempDir()),
		err:     context.DeadlineExceeded,
	}
	tool := Find(ComputerTools(), "ComputerListApps")
	out := tool.Call(context.Background(), map[string]any{}, &Context{Desktop: stub})
	if !out.IsError || !strings.Contains(out.Content, "deadline") {
		t.Fatalf("got %#v", out)
	}
}

func TestLocalDesktopComputerRequiresRuntime(t *testing.T) {
	t.Parallel()
	desk := desktoptest.NewLocalDesktop("u", t.TempDir())
	_, err := desk.ComputerAction(context.Background(), "listApps", nil)
	if err == nil || !strings.Contains(err.Error(), "computer requires workspace runtime") {
		t.Fatalf("err=%v", err)
	}
}
