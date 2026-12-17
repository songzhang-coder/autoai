package kernel

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"autoai/agent/internal/desktop"
	"autoai/agent/internal/plugincontract"
)

// 动作进程协议：终端上起 command，stdin 写一行 ActionRequest 后关闭；
// stderr 每行 {"progress": …} 是进度，其余行是日志；stdout 最后一个非空行是 ActionEnvelope。
const (
	ActionProtocol       = 1
	DefaultActionTimeout = 60 * time.Second
	maxActionStdout      = 8 << 20
	actionLogTail        = 4 << 10
	killGrace            = 5 * time.Second
)

// ErrAction 动作执行失败：插件信封里的 error，或进程未按协议给出信封。
type ErrAction struct {
	Plugin  string
	Action  string
	Code    string
	Message string
}

func (e ErrAction) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("插件 %s 动作 %s 失败（%s）: %s", e.Plugin, e.Action, e.Code, e.Message)
	}
	return fmt.Sprintf("插件 %s 动作 %s 失败: %s", e.Plugin, e.Action, e.Message)
}

// ActionArgv 按终端系统选动作命令：同名系统优先，其次 default。
func ActionArgv(cmd plugincontract.ActionCommand, osName string) ([]string, bool) {
	byOS := map[string]plugincontract.Argv{
		"linux": cmd.Linux, "windows": cmd.Windows, "macos": cmd.Macos, "android": cmd.Android,
	}
	if argv := byOS[osName]; len(argv) > 0 {
		return argv, true
	}
	if len(cmd.Default) > 0 {
		return cmd.Default, true
	}
	return nil, false
}

// ActionTimeout 动作声明的超时，未声明时为 DefaultActionTimeout。
func ActionTimeout(action plugincontract.RuntimeAction) time.Duration {
	if action.TimeoutMs > 0 {
		return time.Duration(action.TimeoutMs) * time.Millisecond
	}
	return DefaultActionTimeout
}

// ActionExec 一次动作进程执行。Dir 为插件克隆在终端工作区内的相对路径，命令里的相对路径以它为基准。
type ActionExec struct {
	Terminal desktop.Desktop
	OS       string
	Dir      string
	Plugin   string
	Action   string
	Spec     plugincontract.RuntimeAction
	Request  plugincontract.ActionRequest
	// ProcEnv 注入目标进程环境（KillTagged 按此收尸）；与 Request.Env（stdin JSON）分开。
	ProcEnv  map[string]string
	Progress func(chunk string)
	Log      func(line string)
}

// ListenProc 长驻动作进程：请求已写入并关闭 stdin，调用方等 Wait 或 Kill。
type ListenProc struct {
	proc desktop.Proc
}

func (p *ListenProc) Wait() error {
	if p == nil || p.proc == nil {
		return nil
	}
	return p.proc.Wait()
}

func (p *ListenProc) Kill() error {
	if p == nil || p.proc == nil {
		return nil
	}
	return p.proc.Kill()
}

func startActionProc(ctx context.Context, x ActionExec) (desktop.Proc, error) {
	fail := func(format string, args ...any) error {
		return ErrAction{Plugin: x.Plugin, Action: x.Action, Message: fmt.Sprintf(format, args...)}
	}
	argv, ok := ActionArgv(x.Spec.Command, x.OS)
	if !ok {
		return nil, fail("未声明终端系统 %s 的 command", x.OS)
	}
	x.Request.V = ActionProtocol
	x.Request.Action = x.Action
	request, err := json.Marshal(x.Request)
	if err != nil {
		return nil, err
	}
	env := map[string]string{"PYTHONDONTWRITEBYTECODE": "1", "PYTHONUTF8": "1", "PYTHONIOENCODING": "utf-8"}
	for k, v := range x.ProcEnv {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		env[k] = v
	}
	proc, err := x.Terminal.StartProc(ctx, desktop.ProcReq{
		Argv: argv,
		Cwd:  x.Dir,
		Env:  env,
	})
	if err != nil {
		return nil, fail("启动 %s: %v", strings.Join(argv, " "), err)
	}
	stdin := proc.Stdin()
	if _, err := stdin.Write(append(request, '\n')); err != nil {
		_ = proc.Kill()
		return nil, fail("写入请求: %v", err)
	}
	if err := stdin.Close(); err != nil {
		_ = proc.Kill()
		return nil, fail("关闭 stdin: %v", err)
	}
	return proc, nil
}

// StartListen 在终端上拉起动作进程并保持，直到 Wait 返回或调用 Kill。
func StartListen(ctx context.Context, x ActionExec) (*ListenProc, error) {
	proc, err := startActionProc(ctx, x)
	if err != nil {
		return nil, err
	}
	go readActionStdout(proc.Stdout())
	go readActionStderr(proc.Stderr(), x.Progress, x.Log)
	return &ListenProc{proc: proc}, nil
}

// RunAction 在终端上执行动作进程并返回通过契约校验的信封；信封带 error 时返回 ErrAction。
func RunAction(ctx context.Context, x ActionExec) (plugincontract.ActionEnvelope, error) {
	fail := func(format string, args ...any) error {
		return ErrAction{Plugin: x.Plugin, Action: x.Action, Message: fmt.Sprintf(format, args...)}
	}
	timeout := ActionTimeout(x.Spec)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	proc, err := startActionProc(ctx, x)
	if err != nil {
		return plugincontract.ActionEnvelope{}, err
	}

	stdoutCh := make(chan stdoutResult, 1)
	go func() { stdoutCh <- readActionStdout(proc.Stdout()) }()
	logCh := make(chan string, 1)
	go func() { logCh <- readActionStderr(proc.Stderr(), x.Progress, x.Log) }()

	waitCh := make(chan error, 1)
	go func() { waitCh <- proc.Wait() }()
	var exitErr error
	select {
	case exitErr = <-waitCh:
	case <-ctx.Done():
		_ = proc.Kill()
		select {
		case <-waitCh:
		case <-time.After(killGrace):
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return plugincontract.ActionEnvelope{}, fail("超时（%s）", timeout)
		}
		return plugincontract.ActionEnvelope{}, ctx.Err()
	}
	out := <-stdoutCh
	logTail := <-logCh

	if out.tooLarge {
		return plugincontract.ActionEnvelope{}, fail("stdout 超过 %d 字节", maxActionStdout)
	}
	line := lastLine(out.data)
	envelope, envErr := parseEnvelope(line)
	if envErr == nil && envelope.Error.Message != "" {
		return plugincontract.ActionEnvelope{}, ErrAction{Plugin: x.Plugin, Action: x.Action, Code: envelope.Error.Code, Message: envelope.Error.Message}
	}
	if exitErr != nil {
		if logTail != "" {
			return plugincontract.ActionEnvelope{}, fail("%v: %s", exitErr, logTail)
		}
		return plugincontract.ActionEnvelope{}, fail("%v", exitErr)
	}
	if envErr != nil {
		if line == "" {
			return plugincontract.ActionEnvelope{}, fail("stdout 没有信封%s", logSuffix(logTail))
		}
		return plugincontract.ActionEnvelope{}, fail("stdout 末行不是合法信封: %v%s", envErr, logSuffix(logTail))
	}
	return envelope, nil
}

type stdoutResult struct {
	data     []byte
	tooLarge bool
}

func readActionStdout(r io.Reader) stdoutResult {
	data, _ := io.ReadAll(io.LimitReader(r, maxActionStdout+1))
	if len(data) > maxActionStdout {
		_, _ = io.Copy(io.Discard, r)
		return stdoutResult{tooLarge: true}
	}
	return stdoutResult{data: data}
}

// readActionStderr 逐行读 stderr：进度行交给 progress，其余行交给 log，并保留末尾一段作为失败说明。
func readActionStderr(r io.Reader, progress func(chunk string), log func(line string)) string {
	br := bufio.NewReader(r)
	var tail []byte
	for {
		line, err := br.ReadBytes('\n')
		if text := bytes.TrimSpace(line); len(text) > 0 {
			if chunk, ok := progressChunk(text); ok {
				if progress != nil {
					progress(chunk)
				}
			} else {
				if log != nil {
					log(string(text))
				}
				tail = append(tail, text...)
				tail = append(tail, '\n')
				if len(tail) > actionLogTail {
					tail = tail[len(tail)-actionLogTail:]
				}
			}
		}
		if err != nil {
			return strings.TrimSpace(string(tail))
		}
	}
}

// progressChunk 解析 {"progress": …} 行：字符串原样，其它值为 JSON 文本。
func progressChunk(line []byte) (string, bool) {
	if line[0] != '{' {
		return "", false
	}
	var msg map[string]json.RawMessage
	if json.Unmarshal(line, &msg) != nil || len(msg) != 1 {
		return "", false
	}
	raw, ok := msg["progress"]
	if !ok {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, true
	}
	return string(raw), true
}

func lastLine(data []byte) string {
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func parseEnvelope(line string) (plugincontract.ActionEnvelope, error) {
	var envelope plugincontract.ActionEnvelope
	if line == "" {
		return envelope, errors.New("empty")
	}
	if err := plugincontract.ValidateActionEnvelopeJSON([]byte(line)); err != nil {
		return envelope, err
	}
	if err := json.Unmarshal([]byte(line), &envelope); err != nil {
		return envelope, err
	}
	return envelope, nil
}

func logSuffix(tail string) string {
	if tail == "" {
		return ""
	}
	return "；stderr: " + tail
}
