package runtimepkg

import (
	"context"
	"errors"
	"testing"

	"autoai/agent/internal/desktop"
	"autoai/agent/internal/desktop/desktoptest"
)

type recListenDesk struct {
	ensured  bool
	device   bool
	released int
	inner    desktop.Desktop
}

func (r *recListenDesk) Ensure(context.Context, string, string) (desktop.Desktop, error) {
	r.ensured = true
	return r.inner, nil
}

func (r *recListenDesk) EnsureDevice(context.Context, string, string) (desktop.Desktop, error) {
	r.device = true
	return r.inner, nil
}

func (r *recListenDesk) Release(string, string) { r.released++ }

type recAligner struct {
	name    string
	prepare int
	fail    error
}

func (a *recAligner) Enabled() bool { return true }

func (a *recAligner) Prepare(context.Context, string, desktop.Desktop) error {
	a.prepare++
	return nil
}

func (a *recAligner) AlignInstalled(_ context.Context, _, _ string, _ desktop.Desktop, name string) error {
	a.name = name
	return a.fail
}

func TestOpenListenWorkspaceAlignsOnlyItsPlugin(t *testing.T) {
	desk := &recListenDesk{inner: desktoptest.NewLocalDesktop("u", t.TempDir())}
	align := &recAligner{}
	got, err := openListenWorkspace(context.Background(), "u", "bot", "rt-1", "dream", desk, align)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || desk.ensured || !desk.device {
		t.Fatalf("ensured=%v device=%v", desk.ensured, desk.device)
	}
	if align.name != "dream" || align.prepare != 1 {
		t.Fatalf("align=%q prepare=%d", align.name, align.prepare)
	}
}

func TestOpenListenWorkspaceReleasesWhenAlignFails(t *testing.T) {
	desk := &recListenDesk{inner: desktoptest.NewLocalDesktop("u", t.TempDir())}
	align := &recAligner{fail: errors.New("dream 不是 git 克隆")}
	_, err := openListenWorkspace(context.Background(), "u", "bot", "rt-1", "dream", desk, align)
	if err == nil || err.Error() != "dream 不是 git 克隆" {
		t.Fatalf("err=%v", err)
	}
	if desk.ensured || desk.released != 1 {
		t.Fatalf("ensured=%v released=%d", desk.ensured, desk.released)
	}
}
