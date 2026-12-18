package linuxhost

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// reaperInterval 空闲扫描间隔。
const reaperInterval = 5 * time.Minute

// ActivityReader 读取用户最近一次活动时间（人工消息、渠道入站、外部 wake）。
type ActivityReader interface {
	LastUserActive(ctx context.Context, userID string) (time.Time, bool, error)
}

// runningDesktop 一台运行中的平台云桌面容器。
type runningDesktop struct {
	Name      string
	UserID    string
	StartedAt time.Time
}

// desktopRuntime 回收器需要的 docker 操作，测试时替换。
type desktopRuntime interface {
	ListRunning(ctx context.Context) ([]runningDesktop, error)
	Stop(ctx context.Context, name string) error
}

// errDockerUnavailable 表示本机 Docker 未安装或 daemon 未运行；空闲扫描直接跳过，不刷 warn。
var errDockerUnavailable = errors.New("docker unavailable")

// dockerUnavailable 识别「Docker 不可用」类错误（CLI 不存在或 daemon/socket 连不上）。
func dockerUnavailable(err error) bool {
	if err == nil {
		return false
	}
	var execErr *exec.Error
	if errors.As(err, &execErr) {
		return true
	}
	if errors.Is(err, exec.ErrNotFound) {
		return true
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		msg := strings.ToLower(string(exitErr.Stderr))
		for _, hint := range []string{
			"cannot connect to the docker daemon",
			"is the docker daemon running",
			"docker daemon is not running",
			"permission denied while trying to connect to the docker daemon",
			"docker.sock: no such file or directory",
		} {
			if strings.Contains(msg, hint) {
				return true
			}
		}
	}
	return false
}

// dockerDesktops 用 docker CLI 实现 desktopRuntime。
type dockerDesktops struct{}

func (dockerDesktops) ListRunning(ctx context.Context) ([]runningDesktop, error) {
	out, err := exec.CommandContext(ctx, "docker", "ps", "--filter", "label=autoai.desktop=1", "--format", "{{.Names}}").Output()
	if err != nil {
		if dockerUnavailable(err) {
			return nil, fmt.Errorf("%w: docker ps: %v", errDockerUnavailable, err)
		}
		return nil, fmt.Errorf("docker ps: %w", err)
	}
	var rows []runningDesktop
	for _, name := range strings.Fields(string(out)) {
		row, err := inspectDesktop(ctx, name)
		if err != nil {
			slog.Warn("desktop idle inspect", "container", name, "err", err)
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// inspectDesktop 读容器启动时间，并从 /home/autoai 挂载源推出用户 ID（…/users/<用户>/…）。
func inspectDesktop(ctx context.Context, name string) (runningDesktop, error) {
	out, err := exec.CommandContext(ctx, "docker", "inspect", "-f",
		`{{.State.StartedAt}}|{{range .Mounts}}{{if eq .Destination "/home/autoai"}}{{.Source}}{{end}}{{end}}`,
		name).Output()
	if err != nil {
		return runningDesktop{}, fmt.Errorf("docker inspect %s: %w", name, err)
	}
	parts := strings.SplitN(strings.TrimSpace(string(out)), "|", 2)
	if len(parts) != 2 {
		return runningDesktop{}, fmt.Errorf("docker inspect %s: unexpected output", name)
	}
	started, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return runningDesktop{}, err
	}
	userID := userIDFromWorkspaceSource(parts[1])
	return runningDesktop{Name: name, UserID: userID, StartedAt: started}, nil
}

func userIDFromWorkspaceSource(src string) string {
	src = filepath.ToSlash(strings.TrimSpace(src))
	idx := strings.Index(src, "/users/")
	if idx < 0 {
		return ""
	}
	rest := src[idx+len("/users/"):]
	if i := strings.Index(rest, "/"); i >= 0 {
		rest = rest[:i]
	}
	return strings.TrimSpace(rest)
}

func (dockerDesktops) Stop(ctx context.Context, name string) error {
	return stopContainer(ctx, name)
}

// idleStopDue 判断容器是否该停：以用户最近活动与容器启动时间中较晚者为准，超过 idle 即停。
// 容器刚被唤醒启动时不会因为用户久未活动而被立刻停掉。
func idleStopDue(now, lastUser, started time.Time, idle time.Duration) bool {
	last := lastUser
	if started.After(last) {
		last = started
	}
	if last.IsZero() {
		return false
	}
	return now.Sub(last) > idle
}

// idleReaper 周期性回收空闲云桌面：只停容器，不删，下次唤醒沿用同一容器与工作区。
type idleReaper struct {
	rt   desktopRuntime
	act  ActivityReader
	idle time.Duration
	now  func() time.Time
}

func (r *idleReaper) sweep(ctx context.Context) {
	rows, err := r.rt.ListRunning(ctx)
	if err != nil {
		if errors.Is(err, errDockerUnavailable) {
			slog.Debug("desktop idle sweep skipped: docker unavailable", "err", err)
			return
		}
		slog.Warn("desktop idle sweep", "err", err)
		return
	}
	for _, d := range rows {
		if d.UserID == "" {
			continue
		}
		last, _, err := r.act.LastUserActive(ctx, d.UserID)
		if err != nil {
			slog.Warn("desktop idle read activity", "user", d.UserID, "err", err)
			continue
		}
		now := r.now()
		if !idleStopDue(now, last, d.StartedAt, r.idle) {
			continue
		}
		if err := r.rt.Stop(ctx, d.Name); err != nil {
			slog.Warn("desktop idle stop", "container", d.Name, "err", err)
			continue
		}
		slog.Info("desktop idle stopped", "user", d.UserID, "container", d.Name,
			"last_user_active", last.Format(time.RFC3339), "idle", idleFor(now, last, d.StartedAt).Round(time.Minute).String())
	}
}

func idleFor(now, lastUser, started time.Time) time.Duration {
	last := lastUser
	if started.After(last) {
		last = started
	}
	return now.Sub(last)
}

// StartIdleReaper 按 idle 时长周期回收空闲云桌面；idle<=0 时不启动。
// host 非空时同时扫本机与已注册 Worker 上的运行桌。
func StartIdleReaper(ctx context.Context, act ActivityReader, idle time.Duration, host ...*Host) {
	if idle <= 0 || act == nil {
		return
	}
	var h *Host
	if len(host) > 0 {
		h = host[0]
	}
	r := &idleReaper{rt: dockerDesktops{}, act: act, idle: idle, now: time.Now}
	go func() {
		t := time.NewTicker(reaperInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				r.sweep(ctx)
				if h != nil {
					sweepRemoteIdle(ctx, h, act, idle, time.Now())
				}
			}
		}
	}()
}

func sweepRemoteIdle(ctx context.Context, h *Host, act ActivityReader, idle time.Duration, now time.Time) {
	if h == nil || h.nodes == nil {
		return
	}
	for _, n := range h.nodes.List() {
		if n.Status == NodeRetired || n.Status == NodeOffline {
			continue
		}
		prov, err := h.ProvisionerFor(n.NodeID)
		if err != nil {
			continue
		}
		desks, err := prov.ListRunning(ctx)
		if err != nil {
			slog.Warn("desktop idle list remote", "node", n.NodeID, "err", err)
			continue
		}
		for _, d := range desks {
			if d.UserID == "" {
				continue
			}
			last, _, err := act.LastUserActive(ctx, d.UserID)
			if err != nil {
				continue
			}
			started := now
			if d.StartedAt != "" {
				if t, err := time.Parse(time.RFC3339Nano, d.StartedAt); err == nil {
					started = t
				}
			}
			if !idleStopDue(now, last, started, idle) {
				continue
			}
			if err := prov.Stop(ctx, d.Name); err != nil {
				slog.Warn("desktop idle stop remote", "node", n.NodeID, "container", d.Name, "err", err)
				continue
			}
			slog.Info("desktop idle stopped", "user", d.UserID, "node", n.NodeID, "container", d.Name)
		}
	}
}
