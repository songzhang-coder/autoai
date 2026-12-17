package desktop

import (
	"encoding/base64"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// relayPty 网关侧 PTY 字节流中继：读来自客户端 output，写经控制面推给客户端。
type relayPty struct {
	id       string
	deviceID string
	reg      *DeviceRegistry
	push     DevicePush

	pr *io.PipeReader
	pw *io.PipeWriter

	openedCh  chan error
	exitCh    chan struct{}
	closed    atomic.Bool
	closeOnce sync.Once
}

func newRelayPty(id, deviceID string, reg *DeviceRegistry, push DevicePush) *relayPty {
	pr, pw := io.Pipe()
	return &relayPty{
		id:       id,
		deviceID: deviceID,
		reg:      reg,
		push:     push,
		pr:       pr,
		pw:       pw,
		openedCh: make(chan error, 1),
		exitCh:   make(chan struct{}),
	}
}

func (p *relayPty) Read(b []byte) (int, error) {
	if p == nil || p.pr == nil {
		return 0, io.EOF
	}
	return p.pr.Read(b)
}

func (p *relayPty) Write(b []byte) (int, error) {
	if p == nil || p.closed.Load() {
		return 0, io.ErrClosedPipe
	}
	if p.push == nil {
		return 0, fmt.Errorf("device push unavailable")
	}
	err := p.push(map[string]any{
		"type":  "runtime.pty.input",
		"ptyId": p.id,
		"data":  base64.StdEncoding.EncodeToString(b),
	})
	if err != nil {
		return 0, err
	}
	return len(b), nil
}

func (p *relayPty) Setsize(cols, rows int) error {
	if p == nil || p.closed.Load() || p.push == nil {
		return nil
	}
	return p.push(map[string]any{
		"type":  "runtime.pty.resize",
		"ptyId": p.id,
		"cols":  cols,
		"rows":  rows,
	})
}

func (p *relayPty) Close() error {
	p.forceClose()
	return nil
}

func (p *relayPty) Wait() error {
	if p == nil {
		return nil
	}
	<-p.exitCh
	return nil
}

func (p *relayPty) writeOut(raw []byte) {
	if p == nil || p.pw == nil || p.closed.Load() {
		return
	}
	_, _ = p.pw.Write(raw)
}

func (p *relayPty) signalOpened(err error) {
	if p == nil {
		return
	}
	select {
	case p.openedCh <- err:
	default:
	}
}

func (p *relayPty) markExit() {
	p.forceClose()
}

func (p *relayPty) forceClose() {
	if p == nil {
		return
	}
	p.closeOnce.Do(func() {
		p.closed.Store(true)
		if p.pw != nil {
			_ = p.pw.Close()
		}
		if p.pr != nil {
			_ = p.pr.Close()
		}
		select {
		case <-p.exitCh:
		default:
			close(p.exitCh)
		}
		if p.push != nil {
			_ = p.push(map[string]any{"type": "runtime.pty.close", "ptyId": p.id})
		}
		if p.reg != nil {
			p.reg.unregisterPty(p.id)
		}
	})
}

func (p *relayPty) waitOpened(timeout time.Duration) error {
	if p == nil {
		return fmt.Errorf("pty relay is required")
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-p.openedCh:
		return err
	case <-timer.C:
		p.forceClose()
		return fmt.Errorf("等待客户端打开 PTY 超时")
	}
}
