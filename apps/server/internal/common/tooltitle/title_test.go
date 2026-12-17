package tooltitle

import "testing"

func TestFromInputPrefersReason(t *testing.T) {
	got := FromInput(map[string]any{
		"reason":  "找级联服务代码",
		"command": "cd ~/project && grep Cascade",
	})
	if got != "找级联服务代码" {
		t.Fatalf("got %q", got)
	}
	if FromInput(map[string]any{"command": "ls -la"}) != "ls -la" {
		t.Fatal("command fallback")
	}
	nested := FromInput(map[string]any{
		"args": map[string]any{
			"reason": "向用户汇报",
			"type":   "text",
		},
		"toolName":           "Reply",
		"providerIdentifier": "autoai-host",
	})
	if nested != "向用户汇报" {
		t.Fatalf("nested=%q", nested)
	}
}
