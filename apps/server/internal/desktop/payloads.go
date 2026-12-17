package desktop

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// DevicePayload 投递到执行目标工作区 .autoai/payloads/ 的版本化文件。
// 通用通道：改网关侧载荷 → 升 Version → 部署后下一跳心跳或登记时自动落地（可选落地后执行）。
type DevicePayload struct {
	Name        string
	Version     string
	Content     []byte
	MatchOS     []string // 空=全平台；否则 os 小写包含任一即匹配
	RequireCaps []string // 空=不限；否则设备须具备全部能力
	RunOnSync   bool     // 版本更新写入后立刻 bash 执行该文件
}

// DesktopInstallPayloadName / DesktopInstallPayloadVersion：用户侧 Linux runtime 按需桌面装配载荷。
// 只打有 desktop cap 的用户终端；平台云桌面（provisionedBy=platform）已是基准镜像，不同步、不执行。
// 改 install_desktop.sh 时必须升 Version；网关重启后设备无需重连，下一次心跳会同步。
const (
	DesktopInstallPayloadName    = "desktop-install"
	DesktopInstallPayloadVersion = "2026.12.01.1"
)

// devicePayloadCatalog 当前网关要同步的全部载荷（可继续追加，不绑死某一业务）。
func devicePayloadCatalog() []DevicePayload {
	return []DevicePayload{
		{
			Name:        DesktopInstallPayloadName,
			Version:     DesktopInstallPayloadVersion,
			Content:     []byte(virtualDesktopInstallScript),
			MatchOS:     []string{"linux"},
			RequireCaps: []string{CapDesktop},
			RunOnSync:   true,
		},
	}
}

// PayloadCatalogStamp 当前载荷目录指纹；网关进程内用它判断某设备是否已对齐本版目录。
func PayloadCatalogStamp() string {
	parts := make([]string, 0, len(devicePayloadCatalog()))
	for _, pl := range devicePayloadCatalog() {
		parts = append(parts, pl.Name+"@"+pl.Version)
	}
	return strings.Join(parts, ",")
}

// devicePayloadSynced 记录本网关进程已成功对齐某设备的目录指纹。
var devicePayloadSynced sync.Map // deviceID → stamp string

var payloadSyncSF singleflight.Group

// DeviceNeedsPayloadSync 该设备是否尚未成功对齐当前网关载荷目录。
func DeviceNeedsPayloadSync(deviceID string) bool {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return false
	}
	want := PayloadCatalogStamp()
	got, ok := devicePayloadSynced.Load(deviceID)
	if !ok {
		return true
	}
	s, _ := got.(string)
	return s != want
}

func markDevicePayloadSynced(deviceID string) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return
	}
	devicePayloadSynced.Store(deviceID, PayloadCatalogStamp())
}

func payloadApplies(info DeviceInfo, pl DevicePayload) bool {
	if len(pl.MatchOS) > 0 {
		osName := strings.ToLower(strings.TrimSpace(info.OS))
		// os 空时不因 MatchOS 直接否决（心跳偶发缺字段），改由 RequireCaps 约束。
		if osName != "" {
			ok := false
			for _, want := range pl.MatchOS {
				want = strings.ToLower(strings.TrimSpace(want))
				if want == "" || strings.Contains(osName, want) {
					ok = true
					break
				}
			}
			if !ok {
				return false
			}
		}
	}
	for _, cap := range pl.RequireCaps {
		if !HasCapability(info.Capabilities, cap) {
			return false
		}
	}
	return true
}

func payloadRelDir() string {
	return path.Join(".autoai", "payloads")
}

func payloadBodyRel(name string) string {
	return path.Join(payloadRelDir(), name)
}

func payloadVersionRel(name string) string {
	return path.Join(payloadRelDir(), name+".version")
}

var payloadSyncGroup sync.Map // deviceID → *sync.Mutex

// SyncDevicePayloads 把适用载荷按版本写入设备工作区（落后或 force 时覆盖）。
func (p runtimePlane) SyncDevicePayloads(ctx context.Context, force bool) error {
	info, ok := p.reg.Get(p.deviceID)
	if !ok {
		return fmt.Errorf("工作环境离线，无法同步载荷")
	}
	muAny, _ := payloadSyncGroup.LoadOrStore(p.deviceID, &sync.Mutex{})
	mu := muAny.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()

	if err := p.Mkdir(ctx, payloadRelDir()); err != nil {
		return fmt.Errorf("创建载荷目录: %w", err)
	}
	applied := 0
	for _, pl := range devicePayloadCatalog() {
		if !payloadApplies(info, pl) {
			continue
		}
		applied++
		if err := p.syncOnePayload(ctx, pl, force); err != nil {
			return fmt.Errorf("同步载荷 %s: %w", pl.Name, err)
		}
	}
	if applied == 0 {
		slog.Info("device payload sync skipped", "deviceId", p.deviceID, "os", info.OS, "caps", info.Capabilities)
	}
	return nil
}

func (p runtimePlane) syncOnePayload(ctx context.Context, pl DevicePayload, force bool) error {
	verRel := payloadVersionRel(pl.Name)
	bodyRel := payloadBodyRel(pl.Name)
	if !force {
		raw, _, err := p.Read(ctx, verRel)
		if err == nil && strings.TrimSpace(string(raw)) == pl.Version {
			if _, err := p.Stat(ctx, bodyRel); err == nil {
				slog.Info("device payload up to date", "deviceId", p.deviceID, "name", pl.Name, "version", pl.Version)
				return nil
			}
		}
	}
	slog.Info("device payload sync write", "deviceId", p.deviceID, "name", pl.Name, "version", pl.Version, "force", force, "run", pl.RunOnSync)
	if err := p.Write(ctx, bodyRel, pl.Content); err != nil {
		return err
	}
	_, _ = p.Exec(ctx, ExecReq{
		Argv:      []string{"chmod", "+x", bodyRel},
		Dir:       ".",
		TimeoutMs: 10_000,
	})
	if pl.RunOnSync {
		res, err := p.Exec(ctx, ExecReq{
			Argv:      []string{"bash", bodyRel},
			Dir:       ".",
			TimeoutMs: int(desktopPkgInstallTO / time.Millisecond),
		})
		if err != nil {
			return err
		}
		if res.TimedOut {
			return fmt.Errorf("执行载荷超时")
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
	}
	return p.Write(ctx, verRel, []byte(pl.Version+"\n"))
}

// SyncPayloadsForDevice 按目录把落后载荷推到该终端；成功才记下本网关目录指纹。
// 平台云桌面跳过：镜像已含完整 DE，desktop-install 只服务用户侧 Linux runtime。
func (m *Manager) SyncPayloadsForDevice(ctx context.Context, userID, deviceID string) error {
	if m == nil {
		return fmt.Errorf("runtime manager is required")
	}
	deviceID = strings.TrimSpace(deviceID)
	userID = strings.TrimSpace(userID)
	if m.isPlatformManagedTerminal(userID, deviceID) {
		markDevicePayloadSynced(deviceID)
		slog.Info("device payload sync skipped", "deviceId", deviceID, "reason", "platform-cloud-desktop")
		return nil
	}
	_, err, _ := payloadSyncSF.Do(deviceID+"@"+PayloadCatalogStamp(), func() (any, error) {
		desk, err := m.Ensure(ctx, userID, deviceID)
		if err != nil {
			return nil, err
		}
		defer m.Release(userID, desk.Target().Ref)
		cd, ok := desk.(*clientDesktop)
		if !ok {
			return nil, nil
		}
		if err := cd.plane().SyncDevicePayloads(ctx, false); err != nil {
			return nil, err
		}
		markDevicePayloadSynced(deviceID)
		slog.Info("device payload sync ok", "deviceId", deviceID, "stamp", PayloadCatalogStamp())

		// 安装完成后自动 ensure：无 rc2 时拉起 Xvfb+XFCE（跳过重复安装，脚本已在 RunOnSync 跑过）。
		info, ok := m.devices.Get(deviceID)
		if !ok {
			info = cd.device
		}
		if HasCapability(info.Capabilities, CapDesktop) && !HasCapability(info.Capabilities, RCProtocol) {
			out, err := cd.plane().ensureDesktop(ctx, false, true)
			if err != nil {
				slog.Warn("device desktop auto-ensure failed", "deviceId", deviceID, "err", err)
				return nil, err
			}
			slog.Info("device desktop auto-ensure ok", "deviceId", deviceID, "display", out.Display, "rc2", out.RC2)
		}
		return nil, nil
	})
	return err
}
