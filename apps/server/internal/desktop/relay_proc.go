package desktop

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

// CursorACPSessionEnvKey 工作环境内 cursor-agent acp 进程的会话标记；KillTagged 与重连清扫用它收尸。
const CursorACPSessionEnvKey = "AUTOAI_ACP_SESSION"

// ListenTagEnvKey 工作环境内插件 listen 进程的标记；同标记只保留一个写入者，起新进程前 KillTagged 收尸。
const ListenTagEnvKey = "AUTOAI_LISTEN_KEY"

// ListenTagValue 生成 listen 进程标记：user/plugin/botId。插件跟随助手，按本尊各一份。
func ListenTagValue(user, plugin string, botID ...string) string {
	base := strings.TrimSpace(user) + "/" + strings.TrimSpace(plugin)
	id := ""
	if len(botID) > 0 {
		id = strings.TrimSpace(botID[0])
	}
	if id == "" {
		return base
	}
	return base + "/" + id
}

// ProcReq 在执行目标内起一个长驻管道进程：Argv 为目标内命令，Cwd 为工作区相对路径或 guest 路径。
type ProcReq struct {
	Argv []string
	Cwd  string
	Env  map[string]string
}

// Proc 执行目标内的长驻管道进程：stdin / stdout / stderr 三路字节流与退出结果。
type Proc interface {
	// ID 进程在控制面的编号。
	ID() string
	// Cmdline 目标内的命令行，供日志展示。
	Cmdline() string
	// Dir 目标内的工作目录（绝对路径）。
	Dir() string
	Stdin() io.WriteCloser
	Stdout() io.Reader
	Stderr() io.Reader
	// Wait 阻塞至进程退出；非零退出码或执行目标断开时返回错误。
	Wait() error
	// Kill 结束目标内进程及其进程组。
	Kill() error
}

// streamBuffer 无界字节缓冲管道：写端永不阻塞（控制面读循环不能被慢读者卡住），读端无数据时等待，关闭后读尽返回 EOF。
type streamBuffer struct {
	mu     sync.Mutex
	cond   *sync.Cond
	buf    bytes.Buffer
	closed bool
}

func newStreamBuffer() *streamBuffer {
	b := &streamBuffer{}
	b.cond = sync.NewCond(&b.mu)
	return b
}

func (b *streamBuffer) Read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for b.buf.Len() == 0 && !b.closed {
		b.cond.Wait()
	}
	if b.buf.Len() == 0 {
		return 0, io.EOF
	}
	return b.buf.Read(p)
}

func (b *streamBuffer) write(p []byte) {
	b.mu.Lock()
	if !b.closed {
		b.buf.Write(p)
	}
	b.mu.Unlock()
	b.cond.Broadcast()
}

func (b *streamBuffer) close() {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	b.cond.Broadcast()
}

// relayProc 网关侧管道进程中继：stdin 写经控制面推给执行目标，stdout / stderr 由目标回推后写入缓冲。
type relayProc struct {
	id       string
	deviceID string
	cmdline  string
	dir      string
	osPid    int
	reg      *DeviceRegistry
	push     DevicePush

	stdout *streamBuffer
	stderr *streamBuffer

	startedCh chan error
	exitCh    chan struct{}
	exitOnce  sync.Once
	exitErr   error
}

func newRelayProc(id, deviceID, cmdline, dir string, reg *DeviceRegistry, push DevicePush) *relayProc {
	return &relayProc{
		id:        id,
		deviceID:  deviceID,
		cmdline:   cmdline,
		dir:       dir,
		reg:       reg,
		push:      push,
		stdout:    newStreamBuffer(),
		stderr:    newStreamBuffer(),
		startedCh: make(chan error, 1),
		exitCh:    make(chan struct{}),
	}
}

func (p *relayProc) ID() string        { return p.id }
func (p *relayProc) Cmdline() string   { return p.cmdline }
func (p *relayProc) Dir() string       { return p.dir }
func (p *relayProc) OSPid() int        { return p.osPid }
func (p *relayProc) Stdout() io.Reader { return p.stdout }
func (p *relayProc) Stderr() io.Reader { return p.stderr }
func (p *relayProc) Stdin() io.WriteCloser {
	return procStdin{p: p}
}

// Wait 阻塞至目标回推退出或控制面断开。
func (p *relayProc) Wait() error {
	<-p.exitCh
	return p.exitErr
}

// Kill 通知目标结束进程组；控制面已断时直接按断开收尾。
func (p *relayProc) Kill() error {
	if p.exited() {
		return nil
	}
	if err := p.push(map[string]any{"type": "runtime.proc.kill", "procId": p.id}); err != nil {
		p.markExit(fmt.Errorf("执行目标控制通道不可用: %w", err))
		return err
	}
	return nil
}

func (p *relayProc) exited() bool {
	select {
	case <-p.exitCh:
		return true
	default:
		return false
	}
}

// markExit 记录退出原因、关闭输出流并从登记表移除；只生效一次。
func (p *relayProc) markExit(err error) {
	p.exitOnce.Do(func() {
		p.exitErr = err
		p.stdout.close()
		p.stderr.close()
		close(p.exitCh)
		if p.reg != nil {
			p.reg.unregisterProc(p.id)
		}
	})
}

func (p *relayProc) signalStarted(err error) {
	select {
	case p.startedCh <- err:
	default:
	}
}

// waitStarted 等待目标确认进程已起；超时或失败时按退出收尾。
func (p *relayProc) waitStarted(timeout time.Duration) error {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-p.startedCh:
		if err != nil {
			p.markExit(err)
		}
		return err
	case <-p.exitCh:
		return p.exitErr
	case <-timer.C:
		_ = p.Kill()
		err := fmt.Errorf("等待执行目标启动进程超时")
		p.markExit(err)
		return err
	}
}

// procStdin 写入即经控制面推给目标进程 stdin；Close 关闭目标进程 stdin。
type procStdin struct{ p *relayProc }

func (w procStdin) Write(b []byte) (int, error) {
	if w.p.exited() {
		return 0, io.ErrClosedPipe
	}
	if err := w.p.push(map[string]any{
		"type":   "runtime.proc.stdin",
		"procId": w.p.id,
		"data":   base64.StdEncoding.EncodeToString(b),
	}); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (w procStdin) Close() error {
	if w.p.exited() {
		return nil
	}
	return w.p.push(map[string]any{"type": "runtime.proc.stdin.close", "procId": w.p.id})
}

func (r *DeviceRegistry) registerProc(p *relayProc) {
	r.mu.Lock()
	r.procs[p.id] = p
	r.mu.Unlock()
}

func (r *DeviceRegistry) unregisterProc(id string) {
	r.mu.Lock()
	delete(r.procs, strings.TrimSpace(id))
	r.mu.Unlock()
}

func (r *DeviceRegistry) procByID(id string) *relayProc {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.procs[strings.TrimSpace(id)]
}

// HandleProcStarted 目标确认管道进程已起；pid 为目标内 OS 进程号（供日志与收尸对照）。
func (r *DeviceRegistry) HandleProcStarted(procID string, osPid int) {
	if p := r.procByID(procID); p != nil {
		if osPid > 0 {
			p.osPid = osPid
		}
		p.signalStarted(nil)
	}
}

// HandleProcError 目标启动管道进程失败。
func (r *DeviceRegistry) HandleProcError(procID, message string) {
	if p := r.procByID(procID); p != nil {
		if strings.TrimSpace(message) == "" {
			message = "执行目标启动进程失败"
		}
		p.signalStarted(fmt.Errorf("%s", message))
	}
}

// HandleProcOutput 目标回推的 stdout / stderr 字节（base64）。
func (r *DeviceRegistry) HandleProcOutput(procID, stream, b64 string) {
	p := r.procByID(procID)
	if p == nil {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) == 0 {
		return
	}
	if stream == "stderr" {
		p.stderr.write(raw)
		return
	}
	p.stdout.write(raw)
}

// HandleProcExit 目标回推进程退出码。
func (r *DeviceRegistry) HandleProcExit(procID string, exitCode int) {
	p := r.procByID(procID)
	if p == nil {
		return
	}
	if exitCode != 0 {
		p.markExit(fmt.Errorf("exit code %d", exitCode))
		return
	}
	p.markExit(nil)
}
