package linuxhost

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestIdleStopDue(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	idle := 12 * time.Hour
	cases := []struct {
		name    string
		last    time.Time
		started time.Time
		want    bool
	}{
		{"idle beyond N hours stops", now.Add(-13 * time.Hour), now.Add(-20 * time.Hour), true},
		{"within N hours keeps", now.Add(-3 * time.Hour), now.Add(-20 * time.Hour), false},
		{"fresh container start keeps even if user idle", now.Add(-30 * time.Hour), now.Add(-time.Minute), false},
		{"no activity record but old container stops", time.Time{}, now.Add(-13 * time.Hour), true},
		{"no record and unknown start keeps", time.Time{}, time.Time{}, false},
	}
	for _, c := range cases {
		if got := idleStopDue(now, c.last, c.started, idle); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestUserIDFromWorkspaceSource(t *testing.T) {
	cases := map[string]string{
		"/opt/autoai/data/.ws-agents/users/g_4acbcdb99a0a1737":            "g_4acbcdb99a0a1737",
		"/opt/autoai/data/.ws-agents/users/v-demo-user/":                  "v-demo-user",
		"/opt/autoai/data/.ws-agents/users/g_4acbcdb99a0a1737/desk-kylin": "g_4acbcdb99a0a1737",
		"/opt/autoai/data/other":                                          "",
	}
	for src, want := range cases {
		if got := userIDFromWorkspaceSource(src); got != want {
			t.Errorf("%s: got %q want %q", src, got, want)
		}
	}
}

type fakeRuntime struct {
	rows    []runningDesktop
	listErr error
	stopped []string
	stopErr error
}

func (f *fakeRuntime) ListRunning(context.Context) ([]runningDesktop, error) {
	return f.rows, f.listErr
}

func (f *fakeRuntime) Stop(_ context.Context, name string) error {
	if f.stopErr != nil {
		return f.stopErr
	}
	f.stopped = append(f.stopped, name)
	return nil
}

type fakeActivity map[string]time.Time

func (f fakeActivity) LastUserActive(_ context.Context, userID string) (time.Time, bool, error) {
	t, ok := f[userID]
	return t, ok, nil
}

func TestSweepStopsOnlyIdleDesktops(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	rt := &fakeRuntime{rows: []runningDesktop{
		{Name: "autoai-desk-idle", UserID: "idle", StartedAt: now.Add(-48 * time.Hour)},
		{Name: "autoai-desk-active", UserID: "active", StartedAt: now.Add(-48 * time.Hour)},
		{Name: "autoai-desk-fresh", UserID: "fresh", StartedAt: now.Add(-time.Minute)},
		{Name: "autoai-desk-nouser", UserID: "", StartedAt: now.Add(-48 * time.Hour)},
	}}
	act := fakeActivity{
		"idle":   now.Add(-13 * time.Hour),
		"active": now.Add(-2 * time.Hour),
		"fresh":  now.Add(-30 * time.Hour),
	}
	r := &idleReaper{rt: rt, act: act, idle: 12 * time.Hour, now: func() time.Time { return now }}
	r.sweep(context.Background())
	if len(rt.stopped) != 1 || rt.stopped[0] != "autoai-desk-idle" {
		t.Fatalf("stopped=%v want only autoai-desk-idle", rt.stopped)
	}
}

func TestSweepSurvivesStopError(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	rt := &fakeRuntime{
		rows:    []runningDesktop{{Name: "autoai-desk-idle", UserID: "idle", StartedAt: now.Add(-48 * time.Hour)}},
		stopErr: errors.New("docker down"),
	}
	r := &idleReaper{rt: rt, act: fakeActivity{}, idle: 12 * time.Hour, now: func() time.Time { return now }}
	r.sweep(context.Background())
	if len(rt.stopped) != 0 {
		t.Fatalf("stopped=%v want none on error", rt.stopped)
	}
}

func TestStartIdleReaperDisabledWhenZero(t *testing.T) {
	StartIdleReaper(context.Background(), fakeActivity{}, 0)
}

func TestDockerUnavailableClassification(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"command not found", &exec.Error{Name: "docker", Err: exec.ErrNotFound}, true},
		{"daemon not running", &exec.ExitError{Stderr: []byte("Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?")}, true},
		{"socket permission", &exec.ExitError{Stderr: []byte("permission denied while trying to connect to the Docker daemon socket")}, true},
		{"generic failure", &exec.ExitError{Stderr: []byte("Error response from daemon: something else")}, false},
	}
	for _, c := range cases {
		if got := dockerUnavailable(c.err); got != c.want {
			t.Errorf("%s: dockerUnavailable()=%v want %v", c.name, got, c.want)
		}
	}
}

// Docker 不可用时只打 debug，不再每 5 分钟刷 warn；其它错误仍保留 warn。
func TestSweepDockerUnavailableDoesNotWarn(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)

	rt := &fakeRuntime{listErr: fmt.Errorf("%w: docker ps: exit status 1", errDockerUnavailable)}
	r := &idleReaper{rt: rt, act: fakeActivity{}, idle: time.Hour, now: time.Now}
	r.sweep(context.Background())
	if strings.Contains(buf.String(), "level=WARN") {
		t.Fatalf("docker unavailable must not emit WARN, got: %s", buf.String())
	}
	if !strings.Contains(buf.String(), "docker unavailable") {
		t.Fatalf("expected debug message for skipped sweep, got: %s", buf.String())
	}

	buf.Reset()
	other := &fakeRuntime{listErr: errors.New("docker ps: exit status 1")}
	r = &idleReaper{rt: other, act: fakeActivity{}, idle: time.Hour, now: time.Now}
	r.sweep(context.Background())
	if !strings.Contains(buf.String(), "level=WARN") {
		t.Fatalf("generic sweep error must still warn, got: %s", buf.String())
	}
}
