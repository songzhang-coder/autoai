package channel

import "testing"

func TestWithSessionPermissionDefaults(t *testing.T) {
	t.Parallel()
	got := withSessionPermissionDefaults(map[string]string{"FOO": "bar"})
	if got["WS_PERMISSION_MODE"] != "default" {
		t.Fatalf("perm mode=%q", got["WS_PERMISSION_MODE"])
	}
	if got["FOO"] != "bar" {
		t.Fatalf("FOO=%q", got["FOO"])
	}
}

func TestWithSessionPermissionDefaultsKeepsOverrides(t *testing.T) {
	t.Parallel()
	got := withSessionPermissionDefaults(map[string]string{"WS_PERMISSION_MODE": "plan"})
	if got["WS_PERMISSION_MODE"] != "default" {
		t.Fatalf("perm mode=%q want default", got["WS_PERMISSION_MODE"])
	}
}
