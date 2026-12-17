// Package desktoptest 提供以本机目录充当工作空间的 desktop.Desktop，供单测注入。
package desktoptest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"autoai/agent/internal/desktop"
)

// confinePath 把 path 限制在 root 内。
func confinePath(root, cwd, raw string) (string, error) {
	root = filepath.Clean(strings.TrimSpace(root))
	if root == "" {
		return "", errors.New("root is required")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "."
	}
	var abs string
	if filepath.IsAbs(raw) {
		abs = filepath.Clean(raw)
	} else {
		base := strings.TrimSpace(cwd)
		if base == "" {
			base = root
		}
		abs = filepath.Clean(filepath.Join(base, raw))
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("path escapes workspace")
	}
	return abs, nil
}

// localFS 在本机 root 树上读写（桌面容器同路径挂载时与容器视图一致）。
type localFS struct {
	Root string
}

// newLocalFS 构造以 root 为唯一可见树的本机执行器。
func newLocalFS(root string) *localFS {
	abs, err := filepath.Abs(strings.TrimSpace(root))
	if err != nil {
		abs = strings.TrimSpace(root)
	}
	return &localFS{Root: abs}
}

func (l *localFS) confine(path, cwd string) (string, error) {
	if l == nil || strings.TrimSpace(l.Root) == "" {
		return "", errors.New("workspace root is required")
	}
	return confinePath(l.Root, cwd, path)
}

func (l *localFS) Read(ctx context.Context, path string) ([]byte, desktop.FileInfo, error) {
	_ = ctx
	abs, err := l.confine(path, "")
	if err != nil {
		return nil, desktop.FileInfo{}, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, desktop.FileInfo{}, err
	}
	if info.IsDir() {
		return nil, fileInfoFrom(info), syscall.EISDIR
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, desktop.FileInfo{}, err
	}
	return data, fileInfoFrom(info), nil
}

func (l *localFS) Write(ctx context.Context, path string, data []byte) error {
	_ = ctx
	abs, err := l.confine(path, "")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	return os.WriteFile(abs, data, 0o644)
}

func (l *localFS) Stat(ctx context.Context, path string) (desktop.FileInfo, error) {
	_ = ctx
	abs, err := l.confine(path, "")
	if err != nil {
		return desktop.FileInfo{}, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return desktop.FileInfo{}, err
	}
	return fileInfoFrom(info), nil
}

func (l *localFS) Remove(ctx context.Context, path string) error {
	_ = ctx
	abs, err := l.confine(path, "")
	if err != nil {
		return err
	}
	return os.RemoveAll(abs)
}

func (l *localFS) Mkdir(ctx context.Context, path string) error {
	_ = ctx
	abs, err := l.confine(path, "")
	if err != nil {
		return err
	}
	return os.MkdirAll(abs, 0o755)
}

func (l *localFS) ReadDir(ctx context.Context, path string, recurse bool) ([]desktop.DirEnt, error) {
	_ = ctx
	abs, err := l.confine(path, "")
	if err != nil {
		return nil, err
	}
	if !recurse {
		entries, err := os.ReadDir(abs)
		if err != nil {
			return nil, err
		}
		out := make([]desktop.DirEnt, 0, len(entries))
		for _, e := range entries {
			ent := desktop.DirEnt{Name: e.Name(), IsDir: e.IsDir()}
			if info, err := e.Info(); err == nil {
				ent.Size = info.Size()
				ent.ModTime = info.ModTime().UnixNano()
			}
			out = append(out, ent)
		}
		return out, nil
	}
	var out []desktop.DirEnt
	err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, relErr := filepath.Rel(abs, p)
		if relErr != nil || rel == "." {
			return nil
		}
		ent := desktop.DirEnt{Name: filepath.ToSlash(rel), IsDir: d.IsDir()}
		if info, err := d.Info(); err == nil {
			ent.Size = info.Size()
			ent.ModTime = info.ModTime().UnixNano()
		}
		out = append(out, ent)
		return nil
	})
	return out, err
}

func (l *localFS) Exec(ctx context.Context, req desktop.ExecReq) (desktop.ExecResult, error) {
	dir := strings.TrimSpace(req.Dir)
	if dir == "" {
		dir = l.Root
	}
	absDir, err := l.confine(dir, "")
	if err != nil {
		return desktop.ExecResult{}, err
	}
	if len(req.Argv) == 0 {
		return desktop.ExecResult{}, errors.New("argv is required")
	}
	timeout := time.Duration(req.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, req.Argv[0], req.Argv[1:]...)
	cmd.Dir = absDir
	cmd.Env = req.Env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	res := desktop.ExecResult{Stdout: stdout.String(), Stderr: stderr.String()}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			res.ExitCode = ee.ExitCode()
			return res, nil
		}
		return res, err
	}
	return res, nil
}

func fileInfoFrom(info os.FileInfo) desktop.FileInfo {
	return desktop.FileInfo{
		Name:    info.Name(),
		Size:    info.Size(),
		Mode:    uint32(info.Mode()),
		ModTime: info.ModTime().UnixNano(),
		IsDir:   info.IsDir(),
	}
}

// localDesktop 本机卷执行面（无图形）。仅用于单测；生产路径走已上线的 client runtime。
// 单测根目录同时充当 guest 与 bind（路径恒等）。
type localDesktop struct {
	*localFS
	userID string
}

// NewLocalDesktop 构造仅本机卷的 desktop.Desktop，供单测注入。
func NewLocalDesktop(userID, root string) desktop.Desktop {
	return &localDesktop{localFS: newLocalFS(root), userID: strings.TrimSpace(userID)}
}

func (l *localDesktop) UserID() string {
	if l == nil {
		return ""
	}
	return l.userID
}
func (l *localDesktop) BindRoot() string {
	if l == nil || l.localFS == nil {
		return ""
	}
	return l.localFS.Root
}
func (l *localDesktop) WorkspaceRoot() string  { return l.BindRoot() }
func (l *localDesktop) Touch()                 {}
func (l *localDesktop) ChromeCDPPort() int     { return 0 }
func (l *localDesktop) Target() desktop.Target { return desktop.Target{Ref: "rt-test0000000001"} }
func (l *localDesktop) DeviceID() string       { return "" }
func (l *localDesktop) Capabilities() []string {
	return []string{"exec", "fs"}
}
func (l *localDesktop) ComputerAction(context.Context, string, map[string]any) (map[string]any, error) {
	return nil, fmt.Errorf("computer requires workspace runtime")
}
func (l *localDesktop) OpenPty(context.Context, desktop.PtyReq) (desktop.PtyIO, error) {
	return nil, fmt.Errorf("pty requires workspace runtime")
}

func (l *localDesktop) Glob(context.Context, desktop.GlobReq) ([]string, error) {
	return nil, fmt.Errorf("glob requires workspace runtime")
}

func (l *localDesktop) Grep(context.Context, desktop.GrepReq) ([]string, error) {
	return nil, fmt.Errorf("grep requires workspace runtime")
}

func (l *localDesktop) KillTagged(string, string) error { return nil }

// StartProc 在本机起管道进程：Cwd 限制在 root 内，进程继承本机环境并叠加 Env。
func (l *localDesktop) StartProc(_ context.Context, req desktop.ProcReq) (desktop.Proc, error) {
	if len(req.Argv) == 0 {
		return nil, errors.New("argv is required")
	}
	dir, err := l.confine(req.Cwd, "")
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(req.Argv[0], req.Argv[1:]...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	for k, v := range req.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdoutR, stdoutW := io.Pipe()
	stderrR, stderrW := io.Pipe()
	cmd.Stdout, cmd.Stderr = stdoutW, stderrW
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &localProc{cmd: cmd, stdin: stdin, stdout: stdoutR, stderr: stderrR, done: make(chan struct{})}
	go func() {
		p.err = cmd.Wait()
		_ = stdoutW.Close()
		_ = stderrW.Close()
		close(p.done)
	}()
	return p, nil
}

type localProc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.Reader
	stderr io.Reader
	done   chan struct{}
	err    error
}

func (p *localProc) ID() string            { return strconv.Itoa(p.cmd.Process.Pid) }
func (p *localProc) Cmdline() string       { return strings.Join(p.cmd.Args, " ") }
func (p *localProc) Dir() string           { return p.cmd.Dir }
func (p *localProc) Stdin() io.WriteCloser { return p.stdin }
func (p *localProc) Stdout() io.Reader     { return p.stdout }
func (p *localProc) Stderr() io.Reader     { return p.stderr }
func (p *localProc) Wait() error           { <-p.done; return p.err }
func (p *localProc) Kill() error           { return syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL) }

// Read/Write 等走 localFS；单测路径可为任意本机绝对路径。
func (l *localDesktop) Read(ctx context.Context, path string) ([]byte, desktop.FileInfo, error) {
	return l.localFS.Read(ctx, filepath.Clean(path))
}
func (l *localDesktop) Write(ctx context.Context, path string, data []byte) error {
	return l.localFS.Write(ctx, filepath.Clean(path), data)
}
func (l *localDesktop) Stat(ctx context.Context, path string) (desktop.FileInfo, error) {
	return l.localFS.Stat(ctx, filepath.Clean(path))
}
func (l *localDesktop) Remove(ctx context.Context, path string) error {
	return l.localFS.Remove(ctx, filepath.Clean(path))
}
func (l *localDesktop) Mkdir(ctx context.Context, path string) error {
	return l.localFS.Mkdir(ctx, filepath.Clean(path))
}
func (l *localDesktop) ReadDir(ctx context.Context, path string, recurse bool) ([]desktop.DirEnt, error) {
	return l.localFS.ReadDir(ctx, filepath.Clean(path), recurse)
}
func (l *localDesktop) Exec(ctx context.Context, req desktop.ExecReq) (desktop.ExecResult, error) {
	return l.localFS.Exec(ctx, req)
}

func (l *localDesktop) EnsureCDP(context.Context) (int, error) {
	return 0, fmt.Errorf("local desktop has no Chromium CDP")
}

func (l *localDesktop) EnsureCursorAgent(context.Context) (string, error) {
	return "cursor-agent", nil
}

func (l *localDesktop) PrepareCursorAuth(_ context.Context, _ []byte) (map[string]string, error) {
	return map[string]string{"XDG_CONFIG_HOME": filepath.Join(l.BindRoot(), ".autoai", "cursor", "config")}, nil
}

func (l *localDesktop) EnsureGit(context.Context) (string, error) {
	return "git", nil
}

func (l *localDesktop) EnsureDesktopForce(ctx context.Context) (desktop.DesktopEnsureResult, error) {
	return l.EnsureDesktop(ctx)
}

func (l *localDesktop) EnsureDesktop(context.Context) (desktop.DesktopEnsureResult, error) {
	return desktop.DesktopEnsureResult{}, fmt.Errorf("local desktop has no virtual display")
}

func (l *localDesktop) DesktopStatus(context.Context) (desktop.DesktopEnsureResult, error) {
	return desktop.DesktopEnsureResult{Message: "local desktop"}, nil
}
