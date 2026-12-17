package tools

import (
	"fmt"
	"testing"
	"time"
)

type notifyCloseConn struct {
	entered chan struct{}
	block   chan struct{}
}

func (c *notifyCloseConn) WriteMessage(int, []byte) error { return nil }
func (c *notifyCloseConn) ReadMessage() (int, []byte, error) {
	<-c.block
	return 0, nil, fmt.Errorf("closed")
}
func (c *notifyCloseConn) Close() error {
	close(c.entered)
	<-c.block
	return nil
}

func TestBrowserSessShutdownClosesOutsideWriteMu(t *testing.T) {
	t.Parallel()
	entered := make(chan struct{})
	block := make(chan struct{})
	s := &browserSess{pending: map[int64]chan cdpReply{}}
	s.ws = &notifyCloseConn{entered: entered, block: block}
	done := make(chan struct{})
	go func() {
		s.close()
		close(done)
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("Close not entered")
	}
	got := make(chan struct{})
	go func() {
		s.writeMu.Lock()
		s.writeMu.Unlock()
		close(got)
	}()
	select {
	case <-got:
	case <-time.After(time.Second):
		t.Fatal("writeMu held across Close")
	}
	close(block)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("close did not return")
	}
}

func TestBrowserSessShutdownOnce(t *testing.T) {
	t.Parallel()
	s := &browserSess{pending: map[int64]chan cdpReply{}}
	s.ws = &notifyCloseConn{entered: make(chan struct{}, 1), block: make(chan struct{})}
	close(s.ws.(*notifyCloseConn).block)
	s.close()
	s.close()
	if !s.closed.Load() {
		t.Fatal("expected closed")
	}
}
