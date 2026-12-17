package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

type stubACPProc struct{}

func (stubACPProc) ID() string              { return "stub" }
func (stubACPProc) Cmdline() string         { return "stub" }
func (stubACPProc) Dir() string             { return "" }
func (stubACPProc) Stdin() io.WriteCloser   { return nil }
func (stubACPProc) Stdout() io.Reader       { return nil }
func (stubACPProc) Stderr() io.Reader       { return nil }
func (stubACPProc) Wait() error             { return nil }
func (stubACPProc) Kill() error             { return nil }

type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func waitPromptFrameID(t *testing.T, buf *safeBuffer, seen map[string]bool) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, line := range strings.Split(buf.String(), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var msg map[string]any
			if json.Unmarshal([]byte(line), &msg) != nil {
				continue
			}
			if msg["method"] != "session/prompt" {
				continue
			}
			id, _ := msg["id"].(string)
			if id != "" && !seen[id] {
				seen[id] = true
				return id
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("session/prompt frame not written")
	return ""
}

func writeACPResponse(t *testing.T, w *io.PipeWriter, id, stopReason string) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  map[string]any{"stopReason": stopReason},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(append(raw, '\n')); err != nil {
		t.Fatal(err)
	}
}

func TestProcessSteerPromptSupersedesInFlight(t *testing.T) {
	var stdin safeBuffer
	stdoutR, stdoutW := io.Pipe()
	t.Cleanup(func() {
		_ = stdoutW.Close()
		_ = stdoutR.Close()
	})
	p := &Process{
		proc:         stubACPProc{},
		stdin:        bufio.NewWriter(&stdin),
		out:          bufio.NewScanner(stdoutR),
		done:         make(chan struct{}),
		initialized:  true,
		acpSessionID: "acp-1",
		cursor:       newCursorDialect("", ""),
	}

	done := make(chan error, 1)
	go func() {
		_, err := p.CallStream(context.Background(), Request{
			Type:      "prompt",
			SessionID: "acp-1",
			Payload:   []byte(`{"text":"first"}`),
		}, nil)
		done <- err
	}()

	seen := map[string]bool{}
	id1 := waitPromptFrameID(t, &stdin, seen)
	if err := p.SteerPrompt("改用 bcrypt"); err != nil {
		t.Fatalf("SteerPrompt: %v", err)
	}
	id2 := waitPromptFrameID(t, &stdin, seen)
	if id1 == id2 {
		t.Fatal("steer must write a new session/prompt id")
	}

	writeACPResponse(t, stdoutW, id1, "cancelled")
	select {
	case err := <-done:
		t.Fatalf("CallStream settled on superseded id: %v", err)
	case <-time.After(80 * time.Millisecond):
	}

	writeACPResponse(t, stdoutW, id2, "end_turn")
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("CallStream: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("CallStream did not return after steered prompt")
	}
}

func TestProcessSteerPromptInactive(t *testing.T) {
	p := &Process{proc: stubACPProc{}, acpSessionID: "acp-1"}
	if err := p.SteerPrompt("hi"); !errors.Is(err, ErrSteerInactive) {
		t.Fatalf("err=%v", err)
	}
}
