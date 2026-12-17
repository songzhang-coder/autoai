package desktop

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

//go:embed install_desktop.sh
var virtualDesktopInstallScript string

// CapDesktop 设备 hello 声明：runtime 能处理 runtime.desktop.ensure（Linux x11）。
const CapDesktop = "desktop"

const desktopEnsureTO = 2 * time.Minute
const desktopPkgInstallTO = 12 * time.Minute

// CapCDP 设备 hello / ensure 后具备本机 Chrome CDP（OpenUrl / Browser*）。
const CapCDP = "cdp"

// DesktopEnsureResult 按需桌面 ensure/status 结果。
type DesktopEnsureResult struct {
	Display string
	RC2     bool
	Owned   bool
	Message string
}

// EnsureDesktop 经 runtime.desktop.ensure 在用户侧 Linux runtime 拉起/复用虚拟桌面，并刷新 caps 含 rc2。
// 先经通用载荷同步/执行 desktop-install（麒麟写 UKUI，其它写 XFCE），再交给 runtime 起桌面会话。
func (p runtimePlane) EnsureDesktop(ctx context.Context) (DesktopEnsureResult, error) {
	return p.ensureDesktop(ctx, false, false)
}

// EnsureDesktopForce 强制重装桌面装配载荷后再 ensure（菜单「更新桌面组件」，仅用户侧 Linux）。
func (p runtimePlane) EnsureDesktopForce(ctx context.Context) (DesktopEnsureResult, error) {
	return p.ensureDesktop(ctx, true, false)
}

func (p runtimePlane) ensureDesktop(ctx context.Context, force, skipInstall bool) (DesktopEnsureResult, error) {
	info, ok := p.reg.Get(p.deviceID)
	if !ok {
		return DesktopEnsureResult{}, errors.New("工作环境离线，无法启用桌面")
	}
	if !HasCapability(info.Capabilities, CapDesktop) {
		return DesktopEnsureResult{}, errors.New("工作环境 runtime 不支持按需桌面，请更新该终端的 Linux runtime 后重试")
	}
	if !skipInstall {
		ReportProgress(ctx, "同步并安装虚拟桌面与 Chrome")
		if err := p.installVirtualDesktopPkgs(ctx, force); err != nil {
			return DesktopEnsureResult{}, fmt.Errorf("启用桌面失败: %w", err)
		}
	}
	ReportProgress(ctx, "启用桌面远控")

	requestID := uuid.NewString()
	res, err := p.rpc(ctx, map[string]any{
		"type":      "runtime.desktop.ensure",
		"requestId": requestID,
	}, desktopEnsureTO+15*time.Second)
	if err != nil {
		return DesktopEnsureResult{}, mapDesktopEnsureErr(err)
	}
	if err := rpcErr(res); err != nil {
		return DesktopEnsureResult{}, fmt.Errorf("启用桌面失败: %w", err)
	}
	out := DesktopEnsureResult{
		Display: strings.TrimSpace(asMapString(res, "display")),
		RC2:     asMapBool(res, "rc2"),
		Owned:   asMapBool(res, "owned"),
		Message: strings.TrimSpace(asMapString(res, "message")),
	}
	if out.RC2 {
		p.reg.AddCapability(p.deviceID, RCProtocol)
		// 安装脚本已落下 ~/.local/bin/autoai-chrome；心跳也会再报，这里先补上便于立刻用 Browser*。
		p.reg.AddCapability(p.deviceID, CapCDP)
	}
	return out, nil
}

func (p runtimePlane) installVirtualDesktopPkgs(ctx context.Context, force bool) error {
	// 先走通用载荷同步，再执行已落地的脚本（版本落后时自动更新）。
	if err := p.SyncDevicePayloads(ctx, force); err != nil {
		return err
	}
	script := payloadBodyRel(DesktopInstallPayloadName)
	res, err := p.Exec(ctx, ExecReq{
		Argv:      []string{"bash", script},
		Dir:       ".",
		TimeoutMs: int(desktopPkgInstallTO / time.Millisecond),
	})
	if err != nil {
		return err
	}
	if res.TimedOut {
		return errors.New("安装虚拟桌面组件超时")
	}
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.Stdout)
		}
		if msg == "" {
			msg = fmt.Sprintf("退出码 %d", res.ExitCode)
		}
		return errors.New(msg)
	}
	return nil
}

// DesktopStatus 查询工作环境桌面状态。
func (p runtimePlane) DesktopStatus(ctx context.Context) (DesktopEnsureResult, error) {
	info, ok := p.reg.Get(p.deviceID)
	if !ok {
		return DesktopEnsureResult{}, errors.New("工作环境离线")
	}
	if !HasCapability(info.Capabilities, CapDesktop) {
		return DesktopEnsureResult{
			RC2:     HasCapability(info.Capabilities, RCProtocol),
			Message: "runtime 不支持按需桌面",
		}, nil
	}
	requestID := uuid.NewString()
	res, err := p.rpc(ctx, map[string]any{
		"type":      "runtime.desktop.status",
		"requestId": requestID,
	}, 20*time.Second)
	if err != nil {
		return DesktopEnsureResult{}, err
	}
	if err := rpcErr(res); err != nil {
		return DesktopEnsureResult{}, err
	}
	return DesktopEnsureResult{
		Display: strings.TrimSpace(asMapString(res, "display")),
		RC2:     asMapBool(res, "rc2"),
		Owned:   asMapBool(res, "owned"),
		Message: strings.TrimSpace(asMapString(res, "message")),
	}, nil
}

func mapDesktopEnsureErr(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "等待设备响应超时"):
		return errors.New("工作环境未在时限内启用桌面（安装组件或启动卡住）。请稍后重试")
	case strings.Contains(msg, "设备未在线"), strings.Contains(msg, "设备控制通道不可用"):
		return fmt.Errorf("工作环境离线，无法启用桌面: %w", err)
	default:
		return fmt.Errorf("启用桌面失败: %w", err)
	}
}

func asMapBool(m map[string]any, key string) bool {
	v, ok := m[key]
	if !ok {
		return false
	}
	b, ok := v.(bool)
	return ok && b
}
