package channel

import (
	"reflect"
	"testing"
)

func TestAcpToolDisplayNameUsesKindNotTitleCommand(t *testing.T) {
	// Cursor Shell：title 常为整段 command，若当 name 会与入参摘要在顶栏重复。
	got := acpToolDisplayName(map[string]any{
		"title": "cd /var/lib/autoai/.ws-agents/agent-runtime && bash ./local_build.sh",
		"kind":  "execute",
		"rawInput": map[string]any{
			"command": "cd /var/lib/autoai/.ws-agents/agent-runtime && bash ./local_build.sh",
		},
	})
	if got != "Bash" {
		t.Fatalf("execute => %q, want Bash", got)
	}
}

func TestAcpToolDisplayNameMCPRawInput(t *testing.T) {
	got := acpToolDisplayName(map[string]any{
		"title": "call deploy",
		"kind":  "other",
		"rawInput": map[string]any{
			"providerIdentifier": "deploy",
			"toolName":           "deploy_exec",
		},
	})
	if got != "mcp__deploy__deploy_exec" {
		t.Fatalf("mcp => %q", got)
	}
}

func TestAcpToolDisplayNameReadKind(t *testing.T) {
	got := acpToolDisplayName(map[string]any{
		"title": "Reading configuration file",
		"kind":  "read",
	})
	if got != "Read" {
		t.Fatalf("read => %q, want Read", got)
	}
}

func TestAcpToolDisplayNameWriteKind(t *testing.T) {
	got := acpToolDisplayName(map[string]any{
		"title": "Write /home/autoai/src/a.ts",
		"kind":  "write",
	})
	if got != "Write" {
		t.Fatalf("write => %q, want Write", got)
	}
}

func TestAcpToolDisplayNameWriteTitleWithPath(t *testing.T) {
	// 无 kind 时 Cursor 常用「Write /abs/path」作 title；不能整段丢成 tool。
	got := acpToolDisplayName(map[string]any{
		"title": "Write /home/autoai/test-file-list.txt",
	})
	if got != "Write" {
		t.Fatalf("Write title+path => %q, want Write", got)
	}
}

func TestAcpPreferToolNameKeepsEditOverTool(t *testing.T) {
	// 线上实录：首包 kind=edit→Edit，后续只带 path 的 update 算出 tool，必须保留 Edit。
	if got := acpPreferToolName("Edit", "tool"); got != "Edit" {
		t.Fatalf("Edit+tool => %q, want Edit", got)
	}
	if got := acpPreferToolName("Edit", "Write"); got != "Write" {
		t.Fatalf("Edit+Write => %q, want Write", got)
	}
	if got := acpPreferToolName("", "tool"); got != "tool" {
		t.Fatalf("empty+tool => %q, want tool", got)
	}
}

func TestAcpActiveToolNameNotRegressedByToolUpdate(t *testing.T) {
	m := &Manager{}
	m.markACPToolStarted("s1", "tu1", "Edit")
	m.markACPToolStarted("s1", "tu1", "tool")
	if got := m.acpActiveToolName("s1", "tu1"); got != "Edit" {
		t.Fatalf("after tool update => %q, want Edit", got)
	}
	name := acpPreferToolName(m.acpActiveToolName("s1", "tu1"), acpToolDisplayName(map[string]any{
		"locations": []any{map[string]any{"path": "/home/autoai/test-filelist.txt"}},
	}))
	if name != "Edit" {
		t.Fatalf("emit name => %q, want Edit", name)
	}
}

func TestAcpToolDisplayNameFromUpdateName(t *testing.T) {
	got := acpToolDisplayName(map[string]any{
		"title": "Write /home/autoai/src/a.ts",
		"name":  "writeToolCall",
	})
	if got != "Write" {
		t.Fatalf("writeToolCall => %q, want Write", got)
	}
}

func TestAcpToolDisplayNameNormalizesRawInputToolName(t *testing.T) {
	got := acpToolDisplayName(map[string]any{
		"title": "Write File",
		"rawInput": map[string]any{
			"toolName":    "writeToolCall",
			"target_file": "/home/autoai/a.ts",
		},
	})
	if got != "Write" {
		t.Fatalf("rawInput.toolName writeToolCall => %q, want Write", got)
	}
}

func TestAcpToolInputFlattensCursorMCPEnvelope(t *testing.T) {
	got := acpToolInput(map[string]any{
		"rawInput": map[string]any{
			"args": map[string]any{
				"type":   "text",
				"text":   "例行无新",
				"reason": "routine",
			},
			"toolName":           "Reply",
			"providerIdentifier": "autoai-host",
		},
	})
	want := map[string]any{
		"type":   "text",
		"text":   "例行无新",
		"reason": "routine",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
}

func TestAcpToolInputMapsTargetFileToPath(t *testing.T) {
	got := acpToolInput(map[string]any{
		"rawInput": map[string]any{
			"toolName":    "writeToolCall",
			"target_file": "/home/autoai/a.ts",
			"contents":    "x",
		},
	})
	m, ok := got.(map[string]any)
	if !ok {
		t.Fatalf("got %#v", got)
	}
	if m["path"] != "/home/autoai/a.ts" {
		t.Fatalf("path => %#v, want /home/autoai/a.ts", m["path"])
	}
}

func TestAcpToolInputExecuteTitleAsCommandFallback(t *testing.T) {
	got := acpToolInput(map[string]any{
		"title": "echo hello",
		"kind":  "execute",
	})
	want := map[string]any{"command": "echo hello"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
}

func TestAcpToolInputFromRawInput(t *testing.T) {
	got := acpToolInput(map[string]any{
		"rawInput": map[string]any{"command": "ls -la"},
	})
	want := map[string]any{"command": "ls -la"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
}

func TestAcpToolInputFromLocationsWhenRawInputEmpty(t *testing.T) {
	got := acpToolInput(map[string]any{
		"title":    "Edit File",
		"rawInput": map[string]any{},
		"locations": []any{
			map[string]any{"path": "/tmp/a.go", "line": float64(10)},
		},
	})
	want := map[string]any{"path": "/tmp/a.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
}

func TestAcpToolInputFromContentDiffPath(t *testing.T) {
	// Cursor Edit：首包常无 rawInput/locations，参数只在 content.diff。
	got := acpToolInput(map[string]any{
		"title": "Edit File",
		"kind":  "edit",
		"content": []any{
			map[string]any{
				"type":    "diff",
				"path":    "/workspace/pkg/foo.go",
				"oldText": "a",
				"newText": "b",
			},
		},
	})
	want := map[string]any{
		"path":    "/workspace/pkg/foo.go",
		"oldText": "a",
		"newText": "b",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
}

func TestAcpToolInputPrefersRawInputPathOverContent(t *testing.T) {
	got := acpToolInput(map[string]any{
		"rawInput": map[string]any{"path": "/from/raw.go"},
		"content": []any{
			map[string]any{"type": "diff", "path": "/from/diff.go", "newText": "x"},
		},
	})
	want := map[string]any{"path": "/from/raw.go", "newText": "x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
}

func TestAcpContentPath(t *testing.T) {
	if got := acpContentPath(nil); got != "" {
		t.Fatalf("nil => %q", got)
	}
	if got := acpContentPath([]any{
		map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "hi"}},
		map[string]any{"type": "diff", "path": "/a/b.ts", "newText": "1"},
	}); got != "/a/b.ts" {
		t.Fatalf("diff path => %q", got)
	}
}
