package app

import (
	"strings"
	"sync"
)

var (
	sessionDetachMu    sync.Mutex
	sessionDetachHooks []func(sessionID string)
)

// RunSessionDetachHooks 在 detach 流程中调用已注册钩子。
func RunSessionDetachHooks(sessionID string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	sessionDetachMu.Lock()
	hooks := append([]func(string){}, sessionDetachHooks...)
	sessionDetachMu.Unlock()
	for _, fn := range hooks {
		fn(sessionID)
	}
}
