package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenRunnerLog_WritesAppend(t *testing.T) {
	root := t.TempDir()
	log := openRunnerLog(root, "sess-1")
	if log == nil {
		t.Fatal("expected log")
	}
	log.write("runner", "started")
	log.write("stderr", "line one")

	data, err := os.ReadFile(filepath.Join(root, "debug", "runner", "sess-1.log"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "[runner] started") {
		t.Fatalf("missing start line: %q", text)
	}
	if !strings.Contains(text, "[stderr] line one") {
		t.Fatalf("missing stderr line: %q", text)
	}
}

func TestOpenRunnerLog_EmptySessionSkipped(t *testing.T) {
	if openRunnerLog("/tmp", "") != nil {
		t.Fatal("expected nil for empty session id")
	}
}
