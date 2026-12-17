package channel

import (
	"testing"
)

func TestAcpIsFileChangeByKindAndDiff(t *testing.T) {
	if !acpIsFileChange(map[string]any{"kind": "edit"}, "tool") {
		t.Fatal("kind=edit should count")
	}
	if !acpIsFileChange(map[string]any{"kind": "write"}, "") {
		t.Fatal("kind=write should count")
	}
	if acpIsFileChange(map[string]any{"kind": "read"}, "Read") {
		t.Fatal("read must not count")
	}
	// 展示名被盖成 tool，仍有 content.diff.path → 算编辑。
	if !acpIsFileChange(map[string]any{
		"content": map[string]any{
			"type": "diff",
			"path": "/home/autoai/a.ts",
		},
	}, "tool") {
		t.Fatal("content.diff.path should count even when name=tool")
	}
	if !acpIsFileChange(map[string]any{}, "Edit") {
		t.Fatal("toolName=Edit should count")
	}
}

func TestAcpFileChangePathFromDiffAndLocations(t *testing.T) {
	got := acpFileChangePath(map[string]any{
		"kind": "edit",
		"content": map[string]any{
			"type": "diff",
			"path": "/home/autoai/src/a.ts",
		},
	}, "tool")
	if got != "/home/autoai/src/a.ts" {
		t.Fatalf("diff path => %q", got)
	}

	got = acpFileChangePath(map[string]any{
		"kind": "edit",
		"locations": []any{
			map[string]any{"path": "/home/autoai/b.ts"},
		},
	}, "Edit")
	if got != "/home/autoai/b.ts" {
		t.Fatalf("locations path => %q", got)
	}

	got = acpFileChangePath(map[string]any{
		"kind": "write",
		"rawInput": map[string]any{
			"target_file": "/home/autoai/c.ts",
		},
	}, "Write")
	if got != "/home/autoai/c.ts" {
		t.Fatalf("target_file => %q", got)
	}
}

func TestToolMutateFilePath(t *testing.T) {
	if got := toolMutateFilePath("Write", map[string]any{"file_path": "a.ts"}); got != "a.ts" {
		t.Fatalf("Write => %q", got)
	}
	if got := toolMutateFilePath("Read", map[string]any{"file_path": "a.ts"}); got != "" {
		t.Fatalf("Read must be empty, got %q", got)
	}
	if got := toolMutateFilePath("CreatePlan", map[string]any{"planFilePath": ".plan/x.md"}); got != ".plan/x.md" {
		t.Fatalf("CreatePlan => %q", got)
	}
}
