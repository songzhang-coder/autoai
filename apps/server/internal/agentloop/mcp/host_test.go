package mcp

import "testing"

func TestMCPReadOnlyHint(t *testing.T) {
	t.Parallel()
	if mcpReadOnlyHint(map[string]any{"name": "write"}) {
		t.Fatal("missing annotations must not be read-only")
	}
	if !mcpReadOnlyHint(map[string]any{
		"annotations": map[string]any{"readOnlyHint": true},
	}) {
		t.Fatal("readOnlyHint true")
	}
	if mcpReadOnlyHint(map[string]any{
		"annotations": map[string]any{"readOnlyHint": false},
	}) {
		t.Fatal("readOnlyHint false")
	}
}
