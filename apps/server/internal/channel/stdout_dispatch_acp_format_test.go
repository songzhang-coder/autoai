package channel

import (
	"reflect"
	"strings"
	"testing"
)

func TestAcpKindToToolNameTable(t *testing.T) {
	cases := map[string]string{
		"execute":   "Bash",
		"read":      "Read",
		"edit":      "Edit",
		"write":     "Write",
		"delete":    "Delete",
		"move":      "Move",
		"search":    "Grep",
		"fetch":     "Fetch",
		"think":     "Think",
		" Execute ": "Bash",
		"unknown":   "",
		"":          "",
	}
	for kind, want := range cases {
		if got := acpKindToToolName(kind); got != want {
			t.Fatalf("acpKindToToolName(%q)=%q want %q", kind, got, want)
		}
	}
}

func TestAcpToolUseMessageShape(t *testing.T) {
	msg := acpToolUseMessage("tu-1", "Bash", nil, "2026-12-19T00:00:00Z")
	if msg["type"] != "assistant" {
		t.Fatalf("type=%v", msg["type"])
	}
	inner := msg["message"].(map[string]any)
	if inner["role"] != "assistant" {
		t.Fatalf("role=%v", inner["role"])
	}
	blocks := inner["content"].([]any)
	block := blocks[0].(map[string]any)
	if block["type"] != "tool_use" || block["id"] != "tu-1" || block["name"] != "Bash" {
		t.Fatalf("unexpected block: %#v", block)
	}
	if block["startedAt"] != "2026-12-19T00:00:00Z" {
		t.Fatalf("startedAt=%v", block["startedAt"])
	}
	if input, ok := block["input"].(map[string]any); !ok || len(input) != 0 {
		t.Fatalf("nil input should become empty map, got %#v", block["input"])
	}

	cmd := "echo hello"
	msg2 := acpToolUseMessage("tu-2", "Bash", map[string]any{"command": cmd}, "")
	block2 := msg2["message"].(map[string]any)["content"].([]any)[0].(map[string]any)
	if block2["input"].(map[string]any)["command"] != cmd {
		t.Fatalf("input lost: %#v", block2["input"])
	}
	if _, has := block2["startedAt"]; has {
		t.Fatalf("empty startedAt should be omitted: %#v", block2)
	}
}

func TestAcpToolResultMessageShape(t *testing.T) {
	okMsg := acpToolResultMessage("tu-1", "done", false, 12)
	inner := okMsg["message"].(map[string]any)
	if okMsg["type"] != "user" || inner["role"] != "user" {
		t.Fatalf("unexpected envelope: %#v", okMsg)
	}
	block := inner["content"].([]any)[0].(map[string]any)
	if block["type"] != "tool_result" || block["tool_use_id"] != "tu-1" || block["content"] != "done" || block["durationMs"] != 12 {
		t.Fatalf("unexpected block: %#v", block)
	}
	if _, has := block["is_error"]; has {
		t.Fatalf("is_error should be omitted for success: %#v", block)
	}

	errMsg := acpToolResultMessage("tu-2", "boom", true, 0)
	errBlock := errMsg["message"].(map[string]any)["content"].([]any)[0].(map[string]any)
	if errBlock["is_error"] != true {
		t.Fatalf("is_error missing for error result: %#v", errBlock)
	}
}

func TestAcpRawOutputTextTable(t *testing.T) {
	if got := acpRawOutputText(nil); got != "" {
		t.Fatalf("nil => %q", got)
	}
	if got := acpRawOutputText("plain"); got != "plain" {
		t.Fatalf("string => %q", got)
	}
	if got := acpRawOutputText(map[string]any{"stdout": "out\n", "stderr": "err\n"}); got != "out\nerr\n" {
		t.Fatalf("stdout/stderr => %q", got)
	}
	if got := acpRawOutputText(map[string]any{"content": "content-text", "stdout": ""}); got != "content-text" {
		t.Fatalf("content => %q", got)
	}
	if got := acpRawOutputText(map[string]any{"error": "bad thing"}); got != "bad thing" {
		t.Fatalf("error => %q", got)
	}
	if got := acpRawOutputText(map[string]any{}); got != "" {
		t.Fatalf("empty map => %q", got)
	}
	got := acpRawOutputText([]any{float64(1), "two"})
	if !strings.Contains(got, "1") || !strings.Contains(got, "two") {
		t.Fatalf("fallback json => %q", got)
	}
}

func TestAcpDiffBlockTextFormatting(t *testing.T) {
	block := map[string]any{
		"path":    "a/b.go",
		"oldText": "old line",
		"newText": "new line\n",
	}
	want := "--- a/b.go\n+++ a/b.go\nold line\nnew line\n"
	if got := acpDiffBlockText(block); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if got := acpDiffBlockText(map[string]any{}); got != "" {
		t.Fatalf("empty block => %q", got)
	}
}

func TestAcpToolUseMessageInputMapNotShared(t *testing.T) {
	in := map[string]any{"command": "ls"}
	block := acpToolUseMessage("tu-3", "Bash", in, "")["message"].(map[string]any)["content"].([]any)[0].(map[string]any)
	if !reflect.DeepEqual(block["input"], in) {
		t.Fatalf("input mismatch: %#v vs %#v", block["input"], in)
	}
}
