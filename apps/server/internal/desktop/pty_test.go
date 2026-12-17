package desktop

import (
	"sync/atomic"
	"testing"
	"time"
)

type fakePtyIO struct{ closed atomic.Bool }

func (f *fakePtyIO) Read([]byte) (int, error)    { select {} }
func (f *fakePtyIO) Write(p []byte) (int, error) { return len(p), nil }
func (f *fakePtyIO) Setsize(int, int) error      { return nil }
func (f *fakePtyIO) Close() error                { f.closed.Store(true); return nil }
func (f *fakePtyIO) Wait() error                 { select {} }

func newTestPty(h *PtyHub) (*PtySession, *fakePtyIO) {
	io := &fakePtyIO{}
	sess := &PtySession{ID: "pty-1", UserID: "u1", io: io, outputDone: make(chan struct{})}
	sess.onDetached = func(gen int) { h.reapAfterGrace(sess, gen) }
	h.byID[sess.ID] = sess
	return sess, io
}

func withGrace(t *testing.T, d time.Duration) {
	old := ptyDetachGrace
	ptyDetachGrace = d
	t.Cleanup(func() { ptyDetachGrace = old })
}

// waitReaped 轮询到 PTY 被回收或超时；全量并发跑测试时回收协程可能晚于宽限期才被调度。
func waitReaped(h *PtyHub, id string, io *fakePtyIO) bool {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if h.Get(id) == nil && io.closed.Load() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

func TestPtyReapedWhenNeverAttached(t *testing.T) {
	withGrace(t, 20*time.Millisecond)
	h := NewPtyHub(nil)
	sess, io := newTestPty(h)
	sess.onDetached(0)
	if !waitReaped(h, sess.ID, io) {
		t.Fatalf("idle pty not reaped")
	}
}

func TestPtyKeptWhenReattachedWithinGrace(t *testing.T) {
	withGrace(t, 40*time.Millisecond)
	h := NewPtyHub(nil)
	sess, io := newTestPty(h)
	sess.onDetached(0)
	sess.mu.Lock()
	sess.attachGen = 1
	sess.mu.Unlock()
	time.Sleep(100 * time.Millisecond)
	if h.Get(sess.ID) == nil || io.closed.Load() {
		t.Fatalf("reattached pty must be kept")
	}
}

func TestPtyReapedAfterLastDetach(t *testing.T) {
	withGrace(t, 20*time.Millisecond)
	h := NewPtyHub(nil)
	sess, io := newTestPty(h)
	sess.mu.Lock()
	sess.attachGen = 2
	sess.mu.Unlock()
	sess.onDetached(2)
	if !waitReaped(h, sess.ID, io) {
		t.Fatalf("detached pty not reaped")
	}
}
