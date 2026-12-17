package runner

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestNormalizeRunnerReadError_EOF(t *testing.T) {
	err := normalizeRunnerReadError(io.EOF, false, nil)
	want := "session runner 连接意外断开（进程退出原因尚未落盘）"
	if err == nil || err.Error() != want {
		t.Fatalf("got %v want %q", err, want)
	}
}

func TestNormalizeRunnerReadError_EOFWithExitErr(t *testing.T) {
	err := normalizeRunnerReadError(io.EOF, false, errors.New("signal: killed"))
	if err == nil || err.Error() != "session runner 已异常退出: signal: killed" {
		t.Fatalf("got %v", err)
	}
}

func TestNormalizeRunnerReadError_FileAlreadyClosedUsesExitError(t *testing.T) {
	exitErr := errors.New("exit status 1")
	err := normalizeRunnerReadError(errors.New("read |0: file already closed"), true, exitErr)
	if err == nil || err.Error() != "session runner 已异常退出（exit status 1）" {
		t.Fatalf("got %v", err)
	}
}

func TestNormalizeRunnerReadError_Passthrough(t *testing.T) {
	orig := errors.New("custom")
	if got := normalizeRunnerReadError(orig, false, nil); got != orig {
		t.Fatalf("got %v", got)
	}
}

func TestFormatRunnerExitError_ExitStatus(t *testing.T) {
	err := formatRunnerExitError(errors.New("exit status 1"))
	if err == nil || err.Error() != "session runner 已异常退出（exit status 1）" {
		t.Fatalf("got %v", err)
	}
}

func TestProcessRunnerFailureError_ExcludesStderrTail(t *testing.T) {
	p := &Process{}
	err := p.runnerFailureError(errors.New("read |0: file already closed"))
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "runner 日志:") {
		t.Fatalf("stderr tail should not be included: %q", err.Error())
	}
}

func TestIsPipeClosedError(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{errors.New("write |1: file already closed"), true},
		{errors.New("write |1: broken pipe"), true},
		{errors.New("The pipe has been ended."), true},
		{io.ErrClosedPipe, true},
		{errors.New("write |1: no space left on device"), false},
		{nil, false},
	} {
		if got := isPipeClosedError(tc.err); got != tc.want {
			t.Fatalf("isPipeClosedError(%v)=%v want %v", tc.err, got, tc.want)
		}
	}
}

func TestGoneWriteErrorClassifiesDeadRunner(t *testing.T) {
	exited := &Process{}
	exited.exited = true
	err := exited.goneWriteError(errors.New("write |1: file already closed"))
	if !IsProcessGoneError(err) {
		t.Fatalf("exited runner write must be ErrProcessGone, got %v", err)
	}
	if !strings.Contains(err.Error(), "session runner") {
		t.Fatalf("message should describe runner exit, got %q", err.Error())
	}
}

func TestGoneWriteErrorKeepsUnrelatedFailure(t *testing.T) {
	alive := &Process{}
	orig := errors.New("write |1: no space left on device")
	if got := alive.goneWriteError(orig); got != orig {
		t.Fatalf("live runner unrelated write failure should pass through, got %v", got)
	}
}

func TestWriteFrameOnDeadRunnerReturnsProcessGone(t *testing.T) {
	p := &Process{}
	p.exited = true
	err := p.writeFrame(map[string]any{"jsonrpc": "2.0", "method": "session/prompt"})
	if !IsProcessGoneError(err) {
		t.Fatalf("write to dead runner must be ErrProcessGone, got %v", err)
	}
}

func TestWriteFrameOnFakeProcessStaysWritable(t *testing.T) {
	var buf bytes.Buffer
	p := &Process{stdin: bufio.NewWriter(&buf)}
	if err := p.writeFrame(map[string]any{"jsonrpc": "2.0", "id": "1", "method": "session/prompt"}); err != nil {
		t.Fatalf("fake process should stay writable, got %v", err)
	}
	if !strings.Contains(buf.String(), "session/prompt") {
		t.Fatalf("frame not written: %q", buf.String())
	}
}

func TestRunnerDisconnectedError_PrefersExitErrEvenIfNotExitedYet(t *testing.T) {
	err := runnerDisconnectedError(false, errors.New("signal: killed"))
	if err == nil || err.Error() != "session runner 已异常退出: signal: killed" {
		t.Fatalf("got %v", err)
	}
}

func TestFormatRunnerExitError_SignalKilled(t *testing.T) {
	err := formatRunnerExitError(errors.New("signal: killed"))
	if err == nil || !strings.Contains(err.Error(), "signal: killed") {
		t.Fatalf("got %v", err)
	}
}
