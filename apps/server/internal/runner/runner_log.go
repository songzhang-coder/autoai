package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// runnerLog 将 session runner 的 stderr 与退出信息追加写入 WS_AGENTS_ROOT/debug/runner/<sessionId>.log。
type runnerLog struct {
	path string
	mu   sync.Mutex
}

func openRunnerLog(agentsRoot, sessionID string) *runnerLog {
	agentsRoot = strings.TrimSpace(agentsRoot)
	sessionID = strings.TrimSpace(sessionID)
	if agentsRoot == "" || sessionID == "" {
		return nil
	}
	dir := filepath.Join(agentsRoot, "debug", "runner")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil
	}
	path := filepath.Join(dir, sessionID+".log")
	if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err != nil {
		return nil
	} else {
		_ = f.Close()
	}
	return &runnerLog{path: path}
}

func (l *runnerLog) write(prefix, message string) {
	if l == nil || strings.TrimSpace(message) == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	ts := time.Now().UTC().Format(time.RFC3339Nano)
	_, _ = fmt.Fprintf(f, "%s [%s] %s\n", ts, prefix, message)
}

func formatProcessExit(err error) string {
	if err == nil {
		return "exit code 0"
	}
	msg := strings.TrimSpace(err.Error())
	if msg == "" {
		return "exited with error"
	}
	return msg
}
