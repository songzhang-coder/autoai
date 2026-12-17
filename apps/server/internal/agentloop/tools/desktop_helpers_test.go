package tools

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"autoai/agent/internal/desktop"
	"autoai/agent/internal/desktop/desktoptest"
)

func TestResolveDesktopDefaultAndSameDevice(t *testing.T) {
	t.Parallel()
	session := &computerStub{Desktop: desktoptest.NewLocalDesktop("u", t.TempDir()), deviceID: "rt-a"}
	tc := &Context{UserID: "u1", Desktop: session}
	desk, release, fail := resolveDesktop(context.Background(), tc, nil, desktop.RCProtocol)
	if fail.IsError {
		t.Fatalf("default: %s", fail.Content)
	}
	release()
	if desk != session {
		t.Fatal("default should reuse session desktop")
	}
	desk, release, fail = resolveDesktop(context.Background(), tc, map[string]any{"deviceId": "rt-a"}, desktop.RCProtocol)
	if fail.IsError {
		t.Fatalf("same device: %s", fail.Content)
	}
	release()
	if desk != session {
		t.Fatal("same deviceId should reuse session desktop")
	}
}

func TestResolveDesktopCrossDeviceEnsureRelease(t *testing.T) {
	t.Parallel()
	session := &computerStub{Desktop: desktoptest.NewLocalDesktop("u", t.TempDir()), deviceID: "rt-a"}
	other := &computerStub{Desktop: desktoptest.NewLocalDesktop("u", t.TempDir()), deviceID: "rt-b"}
	var ensured, released atomic.Int32
	tc := &Context{
		UserID:  "u1",
		Desktop: session,
		DesktopOps: DesktopOps{
			EnsureDesktop: func(_ context.Context, userID, deviceID string) (desktop.Desktop, error) {
				if userID != "u1" || deviceID != "rt-b" {
					t.Fatalf("ensure %s %s", userID, deviceID)
				}
				ensured.Add(1)
				return other, nil
			},
			ReleaseDesktop: func(userID, deviceID string) {
				if userID != "u1" || deviceID != "rt-b" {
					t.Fatalf("release %s %s", userID, deviceID)
				}
				released.Add(1)
			},
		},
	}
	desk, release, fail := resolveDesktop(context.Background(), tc, map[string]any{"deviceId": "rt-b"}, desktop.RCProtocol)
	if fail.IsError {
		t.Fatalf("cross: %s", fail.Content)
	}
	if desk != other {
		t.Fatal("want other desktop")
	}
	release()
	if ensured.Load() != 1 || released.Load() != 1 {
		t.Fatalf("ensured=%d released=%d", ensured.Load(), released.Load())
	}
}

func TestResolveDesktopEnsureWhenSessionDesktopMissing(t *testing.T) {
	t.Parallel()
	other := &computerStub{Desktop: desktoptest.NewLocalDesktop("u", t.TempDir()), deviceID: "rt-b"}
	var ensured atomic.Int32
	tc := &Context{
		UserID: "u1",
		DesktopOps: DesktopOps{
			EnsureDesktop: func(_ context.Context, userID, deviceID string) (desktop.Desktop, error) {
				if userID != "u1" || deviceID != "rt-b" {
					t.Fatalf("ensure %s %s", userID, deviceID)
				}
				ensured.Add(1)
				return other, nil
			},
			ReleaseDesktop: func(string, string) {},
		},
	}
	desk, release, fail := resolveDesktop(context.Background(), tc, map[string]any{"deviceId": "rt-b"}, "cdp")
	if fail.IsError {
		t.Fatalf("ensure without session desktop: %s", fail.Content)
	}
	if desk != other {
		t.Fatal("want ensured desktop")
	}
	release()
	if ensured.Load() != 1 {
		t.Fatalf("ensured=%d", ensured.Load())
	}
}

func TestResolveDesktopUsesEnvWhenSessionDesktopMissing(t *testing.T) {
	t.Parallel()
	other := &computerStub{Desktop: desktoptest.NewLocalDesktop("u", t.TempDir()), deviceID: "rt-env"}
	var ensured atomic.Int32
	tc := &Context{
		UserID: "u1",
		Env:    map[string]string{desktop.EnvWorkspaceDevice: "rt-env"},
		DesktopOps: DesktopOps{
			EnsureDesktop: func(_ context.Context, userID, deviceID string) (desktop.Desktop, error) {
				if userID != "u1" || deviceID != "rt-env" {
					t.Fatalf("ensure %s %s", userID, deviceID)
				}
				ensured.Add(1)
				return other, nil
			},
			ReleaseDesktop: func(string, string) {},
		},
	}
	desk, release, fail := resolveDesktop(context.Background(), tc, nil, "cdp")
	if fail.IsError {
		t.Fatalf("env device: %s", fail.Content)
	}
	if desk != other {
		t.Fatal("want env desktop")
	}
	release()
	if ensured.Load() != 1 {
		t.Fatalf("ensured=%d", ensured.Load())
	}
}

func TestResolveDesktopLacksCap(t *testing.T) {
	t.Parallel()
	session := &computerStub{
		Desktop:  desktoptest.NewLocalDesktop("u", t.TempDir()),
		deviceID: "rt-a",
		caps:     []string{"exec", "fs"},
	}
	tc := &Context{UserID: "u1", Desktop: session}
	_, _, fail := resolveDesktop(context.Background(), tc, nil, desktop.RCProtocol)
	if !fail.IsError || !strings.Contains(fail.Content, "rc2") {
		t.Fatalf("want rc2 error, got %#v", fail)
	}
}

func TestListTerminalsTool(t *testing.T) {
	t.Parallel()
	session := &computerStub{Desktop: desktoptest.NewLocalDesktop("u", t.TempDir()), deviceID: "rt-bound"}
	tc := &Context{
		UserID:  "u1",
		Desktop: session,
		DesktopOps: DesktopOps{
			ListTerminals: func(userID string) ([]TerminalInfo, error) {
				if userID != "u1" {
					t.Fatalf("user=%s", userID)
				}
				return []TerminalInfo{
					{ID: "rt-bound", Label: "bound", Online: true, Capabilities: []string{"exec"}},
					{ID: "rt-mac", Label: "mac", Online: true, Capabilities: []string{"rc2", "cdp"}},
				}, nil
			},
		},
	}
	res := listTerminalsTool{}.Call(context.Background(), nil, tc)
	if res.IsError {
		t.Fatalf("%s", res.Content)
	}
	if !strings.Contains(res.Content, "rt-mac") || !strings.Contains(res.Content, "sessionWorkspaceId") {
		t.Fatalf("content=%s", res.Content)
	}
	if !strings.Contains(res.Content, "rt-bound") {
		t.Fatalf("missing bound id: %s", res.Content)
	}
}

func TestBrowserSessionKey(t *testing.T) {
	t.Parallel()
	if got := browserSessionKey("s1", "rt-a"); got != "s1\x00rt-a" {
		t.Fatalf("got %q", got)
	}
	if got := browserSessionKey("", "rt-a"); got != "_anon\x00rt-a" {
		t.Fatalf("anon=%q", got)
	}
}

func TestComputerListAppsSchemaHasDeviceId(t *testing.T) {
	t.Parallel()
	tool := Find(ComputerTools(), "ComputerListApps")
	schema := tool.InputSchema()
	props, _ := schema["properties"].(map[string]any)
	if props["deviceId"] == nil {
		t.Fatalf("deviceId missing: %#v", schema)
	}
}
