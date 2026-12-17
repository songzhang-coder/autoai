package linuxhost

import (
	"strings"
	"testing"
)

func TestResolveDeskRuntimeURLFromHTTPOrigin(t *testing.T) {
	t.Setenv("AUTOAI_DESK_RUNTIME_WS", "")
	t.Setenv("AUTOAI_HTTP_ORIGIN", "https://desk.example.com")
	t.Setenv("AUTH_PUBLIC_URL", "")
	got := resolveDeskRuntimeURL("u1", 8765, "172.18.0.1")
	if !strings.HasPrefix(got, "wss://desk.example.com/ws/device?") {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(got, "userId=u1") {
		t.Fatalf("missing userId: %q", got)
	}
}

func TestResolveDeskRuntimeURLExplicitWS(t *testing.T) {
	t.Setenv("AUTOAI_DESK_RUNTIME_WS", "ws://gw.internal:8765/ws/device")
	got := resolveDeskRuntimeURL("u2", 8765, "ignored")
	if got != "ws://gw.internal:8765/ws/device?userId=u2" {
		t.Fatalf("got %q", got)
	}
}

func TestResolveDeskRuntimeURLBridgeFallback(t *testing.T) {
	t.Setenv("AUTOAI_DESK_RUNTIME_WS", "")
	t.Setenv("AUTOAI_HTTP_ORIGIN", "")
	t.Setenv("AUTH_PUBLIC_URL", "")
	got := resolveDeskRuntimeURL("u3", 8765, "172.18.0.1")
	if got != "ws://172.18.0.1:8765/ws/device?userId=u3" {
		t.Fatalf("got %q", got)
	}
}
