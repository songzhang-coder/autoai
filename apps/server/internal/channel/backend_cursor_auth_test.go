package channel

import (
	"context"
	"testing"
	"time"

	"autoai/agent/internal/runner"
)

type aliveProc struct{ alive bool }

func (p aliveProc) Kind() runner.BackendKind { return runner.BackendCursorACP }
func (p aliveProc) CallStream(context.Context, runner.Request, func(runner.Event) error) ([]runner.Event, error) {
	return nil, nil
}
func (p aliveProc) Notify(string, map[string]any) error               { return nil }
func (p aliveProc) SendPermissionResponse(map[string]any) error       { return nil }
func (p aliveProc) ReplayPendingPermissions(func(runner.Event) error) {}
func (p aliveProc) SetSessionMode(context.Context, string) error      { return nil }
func (p aliveProc) SteerPrompt(string) error                          { return runner.ErrSteerInactive }
func (p aliveProc) Close() error                                      { return nil }
func (p aliveProc) IsAlive() bool                                     { return p.alive }
func (p aliveProc) SetOnExit(func(error))                             {}
func (p aliveProc) SetLogContext(string, string, string)              {}

func TestCursorBackendReusableRenewsNearExpiry(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	fp := "fp-1"
	fresh := &cursorACPBackend{
		proc:           aliveProc{alive: true},
		envFingerprint: fp,
		authExpiresAt:  now.Add(20 * time.Minute),
	}
	if !cursorBackendReusable(fresh, fp, now) {
		t.Fatal("fresh token should reuse")
	}
	stale := &cursorACPBackend{
		proc:           aliveProc{alive: true},
		envFingerprint: fp,
		authExpiresAt:  now.Add(3 * time.Minute),
	}
	if cursorBackendReusable(stale, fp, now) {
		t.Fatal("near-expiry token should renew")
	}
	dead := &cursorACPBackend{
		proc:           aliveProc{alive: false},
		envFingerprint: fp,
		authExpiresAt:  now.Add(20 * time.Minute),
	}
	if cursorBackendReusable(dead, fp, now) {
		t.Fatal("dead process should start new")
	}
	mismatch := &cursorACPBackend{
		proc:           aliveProc{alive: true},
		envFingerprint: "other",
		authExpiresAt:  now.Add(20 * time.Minute),
	}
	if cursorBackendReusable(mismatch, fp, now) {
		t.Fatal("fingerprint change should start new")
	}
}
