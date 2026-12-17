package desktop

import (
	"context"
	"io"
	"strings"
	"time"
)

// clientDesktop 已上线 runtime 设备上的工作空间（经 /ws/device 中继）。
type clientDesktop struct {
	userID string
	device DeviceInfo
	target Target
	reg    *DeviceRegistry
	// skipDesktopInstall：平台云桌面已是基准镜像，ensure 只挂 rc2，不跑 desktop-install。
	skipDesktopInstall bool
	refs               int
	lastUsed           time.Time
}

func (d *clientDesktop) UserID() string { return d.userID }

// OS 设备上报的系统（linux | windows | macos | android）。
func (d *clientDesktop) OS() string {
	if d == nil {
		return ""
	}
	return d.device.OS
}
func (d *clientDesktop) Target() Target { return d.target }

// DeviceID 承接该工作空间的设备号。
func (d *clientDesktop) DeviceID() string {
	if d == nil {
		return ""
	}
	return d.device.DeviceID
}

func (d *clientDesktop) Capabilities() []string {
	if d == nil {
		return nil
	}
	return append([]string(nil), d.device.Capabilities...)
}

// BindRoot 返回设备工作空间物理根（设备本机路径）。
func (d *clientDesktop) BindRoot() string {
	if d == nil {
		return ""
	}
	return strings.TrimSpace(d.device.WorkspaceRoot)
}

// WorkspaceRoot 工作区根即设备上报的 WorkspaceRoot。
func (d *clientDesktop) WorkspaceRoot() string { return d.BindRoot() }
func (d *clientDesktop) ChromeCDPPort() int {
	if d == nil {
		return 0
	}
	return d.device.CDPPort
}
func (d *clientDesktop) Touch() {
	if d != nil {
		d.lastUsed = time.Now()
	}
}

// plane 客户端工作空间的数据面：设备上报的本机工作区根 + 该设备控制通道。
func (d *clientDesktop) plane() runtimePlane {
	return runtimePlane{reg: d.reg, deviceID: d.device.DeviceID, root: d.device.WorkspaceRoot, touch: d.Touch}
}

func (d *clientDesktop) Read(ctx context.Context, path string) ([]byte, FileInfo, error) {
	return d.plane().Read(ctx, path)
}

func (d *clientDesktop) Write(ctx context.Context, path string, data []byte) error {
	return d.plane().Write(ctx, path, data)
}

// WriteReader 流式写入工作区文件（大文件按片经控制面 append）。
func (d *clientDesktop) WriteReader(ctx context.Context, path string, r io.Reader) error {
	return d.plane().WriteReader(ctx, path, r)
}

func (d *clientDesktop) Stat(ctx context.Context, path string) (FileInfo, error) {
	return d.plane().Stat(ctx, path)
}

func (d *clientDesktop) ReadDir(ctx context.Context, path string, recurse bool) ([]DirEnt, error) {
	return d.plane().ReadDir(ctx, path, recurse)
}

func (d *clientDesktop) Exec(ctx context.Context, req ExecReq) (ExecResult, error) {
	return d.plane().Exec(ctx, req)
}

// OpenPty 经控制面在客户端本机起交互壳并中继字节流。
func (d *clientDesktop) OpenPty(ctx context.Context, req PtyReq) (PtyIO, error) {
	_ = ctx
	return d.plane().OpenPty(req)
}

// ComputerAction 经控制面调用执行目标 runtime.computer.action（客户端本机 AX / Accessibility）。
func (d *clientDesktop) ComputerAction(ctx context.Context, action string, args map[string]any) (map[string]any, error) {
	return d.plane().ComputerAction(ctx, action, args)
}

// StartProc 经执行目标内 autoai-runtime 起长驻管道进程。
func (d *clientDesktop) StartProc(ctx context.Context, req ProcReq) (Proc, error) {
	_ = ctx
	return d.plane().StartProc(req)
}

func (d *clientDesktop) Remove(ctx context.Context, path string) error {
	return d.plane().Remove(ctx, path)
}

func (d *clientDesktop) Mkdir(ctx context.Context, path string) error {
	return d.plane().Mkdir(ctx, path)
}

func (d *clientDesktop) Glob(ctx context.Context, req GlobReq) ([]string, error) {
	return d.plane().Glob(ctx, req)
}

func (d *clientDesktop) Grep(ctx context.Context, req GrepReq) ([]string, error) {
	return d.plane().Grep(ctx, req)
}

func (d *clientDesktop) KillTagged(key, value string) error {
	return d.plane().KillTagged(key, value)
}

// EnsureCursorAgent 经工作空间内 autoai-runtime 探测/安装 Cursor CLI。
func (d *clientDesktop) EnsureCursorAgent(ctx context.Context) (string, error) {
	return d.plane().EnsureCursorAgent(ctx)
}

// PrepareCursorAuth 经工作空间内 autoai-runtime 写入鉴权并返回进程环境。
func (d *clientDesktop) PrepareCursorAuth(ctx context.Context, authJSON []byte) (map[string]string, error) {
	return d.plane().PrepareCursorAuth(ctx, authJSON)
}

// EnsureGit 经工作空间内 autoai-runtime 探测/安装 git。
func (d *clientDesktop) EnsureGit(ctx context.Context) (string, error) {
	return d.plane().EnsureGit(ctx)
}

// EnsureDesktop 经工作空间内 autoai-runtime 按需拉起/复用虚拟桌面。
func (d *clientDesktop) EnsureDesktop(ctx context.Context) (DesktopEnsureResult, error) {
	return d.plane().ensureDesktop(ctx, false, d.skipDesktopInstall)
}

// EnsureDesktopForce 强制重同步桌面装配载荷后再 ensure（仅用户侧 Linux runtime）。
func (d *clientDesktop) EnsureDesktopForce(ctx context.Context) (DesktopEnsureResult, error) {
	return d.plane().ensureDesktop(ctx, true, d.skipDesktopInstall)
}

// DesktopStatus 查询工作环境桌面状态。
func (d *clientDesktop) DesktopStatus(ctx context.Context) (DesktopEnsureResult, error) {
	return d.plane().DesktopStatus(ctx)
}
