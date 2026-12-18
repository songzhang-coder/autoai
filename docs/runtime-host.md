# Web / Flutter + 轻量 runtime

UI 在浏览器（`apps/web`）与 Flutter 客户端（`apps/mobile`，Android 先发、iOS 预留）。执行面是无头 `autoai-runtime`（`apps/runtime`），出站连网关 `/ws/device`。Flutter 聊天走 `/ws?channel=mobile` 挂助手 bot 主会话；设置页开启远控时由 App 前台服务常驻 runtime 并上报 `rc2`。

## 设备身份

`deviceId` 由 runtime **自行计算**：`rt-` + 机器标识 sha256 的前 16 位 hex（Linux `/etc/machine-id` 或 `~/.config/autoai/machine-id`，macOS `IOPlatformUUID`，Windows `MachineGuid`，Android `~/.config/autoai/machine-id`，首次生成后落下）。点「添加」只签发安装 **token**（下载/安装命令），不写终端、不占设备行；首次 `device.register` 再绑定到算出的 `rt-*`。同用户未安装的安装票只保留最新一张；同机再添加会换令牌、**id 不变**。

平台内置 Linux 图形环境与用户自建本机/SSH **同一套**计算与登记（`kind=client`）；容器 entrypoint 把 `machine-id` 落到用户持久卷，容器重建 id 不变。终端列表只展示已登记的 `rt-*`。

## 接入路径

| 路径 | 做法 |
|---|---|
| 平台内置 Linux（Ubuntu） | 镜像 `autoai/user-desktop`；新用户首次登录自动创建（`desktop.OnUserReady` → `SeedPlatformDesktop`）；也可「新建 Ubuntu 云桌面」→ `POST /api/runtime/terminals`（`provisionedBy=platform`）→ `linuxhost` 经 `DeskProvisioner` 在本机或物理机 Worker 上创建容器并绑定；之后只 start/stop，网关重启与空闲都保留；解绑才删除，解绑后用按钮再建。云桌**不挂宿主 docker.sock**，桌内 Docker 用 rootless DinD；Browser* 走 device WS CDP，不再映射宿主 CDP 口 |
| 本机 | 还没有助手时，在「新建助手」弹窗点「添加本机」；已有助手时，打开该助手的设置 →「插件设置」→「远控」→「添加环境」→「添加本机」→ 复制安装命令 → 本机终端粘贴 |
| Android（App） | 安装 `apps/mobile` APK → 登录 → 设置开启远控（内嵌 runtime）。上线后只作远控调试机（rc2 画面），不能切成工作空间。聊天与 Web 共用助手 bot 主会话 |
| SSH 主机 | 同样用「添加本机」→ 复制 Linux 安装命令 → 在目标机自行执行（不代存 SSH 密钥）。Linux 安装会 `loginctl enable-linger`，SSH 断开后 runtime 仍常驻 |

### 运行配置与并行隔离（`--config` / `--no-env-overrides`）

`autoai-runtime` 的配置文件路径优先级：`--config PATH` > `AUTOAI_CONFIG` > `~/.autoai/config.json`；文件字段为 `url`、`token`、`workspaceRoot`（字段值默认仍由环境变量 `AUTOAI_RUNTIME_URL` / `AUTOAI_RUNTIME_TOKEN` / `HOME` 覆盖）。

在已有 autobot 会话的 shell 里直接启动第二个 runtime 时，环境里可能继承了宿主 runtime 的 `AUTOAI_CONFIG`、`AUTOAI_RUNTIME_URL`、`AUTOAI_RUNTIME_TOKEN`。这些变量会让新实例连到宿主网关、甚至用宿主令牌重复 claim 设备，顶掉宿主 workspace（日志表现为 `Connection reset without closing handshake` 重连循环）。隔离运行请用下面两种方式之一：

```bash
# 方式一：显式 --config（自动忽略继承的 AUTOAI_CONFIG / AUTOAI_RUNTIME_*，并打印 warning）
env -i HOME=/path/to/isolated-home PATH=/usr/bin:/bin \
  autoai-runtime --config /path/to/isolated-runtime.json

# 方式二：--no-env-overrides 强制只读配置文件，不读任何 AUTOAI_* 覆盖
autoai-runtime --no-env-overrides --config /path/to/isolated-runtime.json
```

- `--config PATH` 显式指定时以文件为准：若环境中仍有 `AUTOAI_CONFIG`（指向别的路径）或 `AUTOAI_RUNTIME_URL` / `AUTOAI_RUNTIME_TOKEN`，runtime 会打印一行 `warning: ignoring inherited environment variable(s) ...` 并忽略它们。
- `--no-env-overrides` 同样忽略上述环境变量；`HOME` 仍用于补齐 `workspaceRoot` 与计算机器标识。
- **并行实例要同时隔离机器标识与工作目录**：`deviceId` 由 `${HOME}/.config/autoai/machine-id`（或 `/etc/machine-id`）计算，不受 `--config` 影响；请给隔离实例独立 `HOME`（或独立 `machine-id` 文件）与独立 `workspaceRoot`，避免与宿主实例同 id 互相顶号。
- 不使用上述开关时保持旧行为：环境变量优先于配置文件。

工作环境模块（`desktop`）只认已上线的 client 设备；**不起容器**。内置容器由独立宿主包负责，经装配层在 Ensure 前拉起。

安装命令形态（与界面「添加本机」给出的命令一致；`-k` 用于网关使用自签证书的情况）：

```bash
curl -kfsSL "https://<网关>/api/runtime/install.sh?userId=…&token=…" | bash
```

Linux/Android/macOS 安装脚本（`install.sh`）支持参数（经 `bash -s --` 传入）：`--no-restart` 只更新二进制与配置、不停不重启旧 runtime；`--dry-run` 只打印检测结果与目标路径、不下载不写文件；`--config PATH` 使用独立配置文件路径（默认 `~/.autoai/config.json`）。脚本不会执行全局 `systemctl --user stop` 或全局 `pkill`：只按 pidfile 精确停止 `AUTOAI_CONFIG` 指向本配置的旧进程；macOS 还会校验 LaunchAgent plist 指向本配置，只停 app 路径且 `AUTOAI_CONFIG` 匹配的进程。覆盖配置与二进制前会备份为 `*.bak.<时间戳>`（macOS 旧 `.app` 备份到 `~/.autoai/backups/*.bak.<时间戳>`）；若已有 systemd user unit 或 LaunchAgent plist 指向别的配置会拒绝覆盖并退出。不传 `--no-restart` 时脚本会停止并重启与本配置对应的 runtime，在共享机器上运行前请先确认。

> **安装脚本验证范围：** Linux 安装脚本有 14 个安装脚本单元测试（含 `--dry-run`、备份、精准停止、非交互 linger、启动存活校验与 glibc 预检断言）、静态审计与隔离验证；Windows / macOS 安装脚本目前仅有静态/文本断言单测，**真机安装与真实重启路径尚未验证**（暂记为未验证）。在共享机器上运行前请先阅读脚本头部说明，并用 `--dry-run` / `--no-restart` 确认行为；Windows 脚本支持 `-DryRun` / `-NoRestart` / `-ConfigPath`。

Windows（在 PowerShell 中执行；先用 Windows 自带的 `curl.exe` 下载到临时目录再运行，下载失败时不会执行临时目录里上一次留下的脚本）：

```powershell
curl.exe -kfsSL "https://<网关>/api/runtime/install.ps1?userId=…&token=…" -o "$env:TEMP\autoai-install.ps1"; if ($LASTEXITCODE -eq 0) { powershell -NoProfile -ExecutionPolicy Bypass -File "$env:TEMP\autoai-install.ps1" } else { Write-Host "autoai: install script download failed; not running the installer" }
```

Windows 脚本同样支持 `-NoRestart`、`-DryRun`、`-ConfigPath <PATH>`：覆盖 `config.json`/`autoai-runtime.exe` 前备份为 `*.bak.<时间戳>`；只读取本配置 pidfile 并核对进程可执行文件路径后 `Stop-Process -Id`，不使用 `Get-Process -Name autoai-runtime | Stop-Process` 之类的全局停止。

本机（macOS）闭环：

1. 安装脚本把 runtime 装成 `~/.autoai/AutoAI Runtime.app`（`CFBundleIdentifier=com.autoai.runtime`），`codesign` + `lsregister` 后执行 `--grant-rc` 申请辅助功能 / 屏幕录制。
2. 解绑（本机与平台云桌面同一入口 `DELETE /api/runtime/terminals/{id}`）：
   - **立刻**从终端列表删除。
   - **本机在线**：推 `runtime.self_uninstall` → 本机清 TCC / 删目录 → 吊销令牌 → 踢线。
   - **本机离线**：令牌留下并记 `pendingUninstall`；再次上线再推卸载；**不上线就算了**（不靠 401「再认证」清权限）。
   - **平台云桌面**：吊销令牌、踢线、清平台设备/安装票，并由 `linuxhost` 停止并删除容器及该品类工作区目录 `desk-{flavor}`。再次「新建云桌面」才创建。
   - 卸载日志（本机）：`/tmp/autoai-runtime-uninstall.log`。

## 制品

版本源：`apps/runtime/Cargo.toml` 的 `version`（semver）。发版先 bump，再编各平台。

构建：`bun run build:runtime`（当前平台，会写 sidecar）。需要 Rust 1.96+；Linux 上还需要 C 编译器、C++ 编译器（`g++`，`openh264-sys2` 依赖 C++ 工具链）、`pkg-config` 和 ALSA 开发头文件（Debian/Ubuntu：`build-essential pkg-config libasound2-dev`），以及 `libstdc++-11-dev`（或对应的 libstdc++ 开发包）、`linux-libc-dev`，运行时需要 `libasound.so.2`；缺任一依赖会出现 `cargo build` exit 101 或链接失败。**Linux 运行环境要求 glibc ≥ 2.34**（如 Ubuntu 22.04+ / Debian 12+ / RHEL 9+）；CentOS 7（glibc 2.17）暂不支持，安装脚本会在下载前用 `getconf GNU_LIBC_VERSION` / `ldd --version` 预检并在低于 2.34 时明确报错退出（检测不到时放行）。交叉编译后放入 `AUTOAI_RUNTIME_ARTIFACTS`（默认 `{WS_AGENTS_ROOT}/runtime-artifacts`），并对每个二进制执行 `scripts/write-runtime-manifest.sh <bin>`：

- `autoai-runtime-darwin-arm64` / `autoai-runtime-darwin-x64`（+ `.json`）
- `autoai-runtime-linux-arm64` / `autoai-runtime-linux-x64`（+ `.json`）
- `autoai-runtime-windows-arm64.exe` / `autoai-runtime-windows-x64.exe`（+ `.exe.json`）
- `autoai-runtime-android-arm64`（`scripts/build-runtime-android.sh`，需 Android NDK；Android 本阶段不接网关自更新）

sidecar 字段：`version` / `sha256` / `size` / `publishedAt`。网关 `GET /api/runtime/version` 优先读清单；客户端连上后对照 semver，落后则静默下载校验并替换重启。Web 终端列表展示 `version` / `latestVersion` / `updateAvailable`，可 `POST /api/runtime/terminals/{id}/update` 立即推 `runtime.self_update`。

各桌面制品均带 `audio`（Linux 为 `linux-audio`）。Linux 安装脚本会装好 `libasound2` / `alsa-lib`，保证本机听说可用。

Linux 制品带 `x11` feature，并上报 `desktop`；**运行时**仅在能连上 DISPLAY 时上报 `rc2`（无桌面 SSH/headless 经 `desktop/ensure` 按云桌面功能清单解压到 `~/.autoai/desktop` 再起 XFCE，见 [remote-control-v2.md](remote-control-v2.md)；未启用时远控页签挂工作环境 PTY）。

## 设备载荷（通用文件升级）

网关维护版本化载荷目录（`devicePayloadCatalog`）：同步到工作区 `.autoai/payloads/<name>`（带 `.version`）。触发：`device.register`、以及**心跳**（本网关进程尚未对齐当前目录指纹时）。设备盘上 Version 落后才写入；`RunOnSync` 写入成功后立刻执行。改载荷必须升 Version 并部署网关——**已在线设备不必重连**，下一次心跳会拉。也可点「更新桌面组件」/`force` ensure。当前首个载荷为 `desktop-install`（Linux + `desktop`）；后续脚本走同一通道追加。

## 能力

| 能力 | 说明 |
|---|---|
| exec / fs / pty / proc / search | 全平台（含 Android） |
| desktop | Linux x11 制品：可 `runtime.desktop.ensure` 按需虚拟桌面 |
| rc2 | macOS / Windows 内置；Linux 需 x11 且 DISPLAY 可用（含 ensure 后） |
| cdp | macOS / Windows 本机专用 Chrome；Linux 在 DISPLAY 可用且本机有 Chrome/`autoai-chrome` 时上报（含云桌面；按需桌面 ensure 时会解压 Google Chrome 并写入 `~/.local/bin/autoai-chrome`）。经 `runtime.chrome.ensure` 拉起调试口，OpenUrl / Browser* 走 `runtime.cdp.*` 中继 |
| computer | macOS / Windows / Linux X11；截图/键鼠走同一 rc Backend；控件树 Linux 用 AT-SPI，桌面客户端用可见窗口 [eN] |
| audio | macOS / Windows / Linux（非 Android）：本机声卡 loopback，经 `runtime.audio.open` → `/ws/device/audio` 挂入会话 `/ws/voice`；由 `POST /api/sessions/voice/loopback?sessionId=` 触发。通式设备名 `AutoAI Speaker`（采集）/ `AutoAI Mic`（播放）；Linux 桌面装配优先 `snd-aloop` 硬件环回（会议等 ALSA 客户端可枚举），Pulse 挂到这对卡；无 aloop 时退回 null-sink。通话中 Omni 用 `ask_bot` 交接 Host Bot 取信息 |

## API

- `POST /api/runtime/devices` — 签发安装 token + 安装命令（装好连上后 claim 为 `rt-*`）
- `POST /api/runtime/devices/ssh` — 签发带 SSH 元数据的安装命令（不代存密钥）
- `POST /api/runtime/devices/{id}/provision` — 重新下发安装命令
- `DELETE /api/runtime/devices/{id}` — 吊销令牌
- `GET /api/runtime/terminals` — 列出已登记终端；新用户若仍在初始化云桌面则 `seeding=true`
- `POST /api/runtime/terminals` — 新建（`provisionedBy=platform` 创建平台云桌面；已有则 409）
- `DELETE /api/runtime/terminals/{id}` — 解绑终端（本机与云桌面同一入口）
- `POST /api/runtime/terminals/{id}/update` — 向在线客户端推送 `runtime.self_update`
- `POST /api/runtime/desktop/ensure` — 在指定设备按需拉起/复用虚拟桌面
- `GET /api/runtime/desktop/status?deviceId=` — 查询桌面状态
- `GET /api/runtime/install.sh` / `install.ps1` — 公开安装脚本（userId+token 鉴权）
- `GET /api/runtime/download` — 下载对应 os/arch 二进制（响应头可含 `X-AutoAI-Runtime-Version` / `X-AutoAI-Runtime-SHA256`）
- `GET /api/runtime/version` — 制品 semver + sha256（无 sidecar 时回落 mtime/size）

## 多节点云桌（物理机 Worker）

网关做控制面；Ubuntu 24.04 物理机跑 `desk-worker` + Docker。人机远控与 Agent Computer*/Browser* 仍走 `/ws/device`，与节点位置无关。

| 项 | 口径 |
|---|---|
| Worker OS | Ubuntu 24.04 |
| 宿主 sock | 不挂进云桌；桌内 rootless DinD |
| Runtime URL | `AUTOAI_DESK_RUNTIME_WS` 或 `AUTOAI_HTTP_ORIGIN` / `AUTH_PUBLIC_URL` 派生；缺省回落 desk bridge |
| 家目录 | 本机：`{WS_AGENTS_ROOT}/users/{uid}/desk-{flavor}`；Worker：`AUTOAI_DESK_HOMES_ROOT`（默认 `/var/lib/autoai/users`） |
| 粘性 | `host/{uid}/linuxhost-{flavor}.json` 含 `deviceId` / `nodeId` / `site` / `publishHost`。`nodeId` 空：有 desk-worker 则 `PickReady` 钉一台，无机群钉 `local`。已钉某 Worker：Ensure 始终打该节点（心跳过期只等待，改钉走 `POST /api/desk/desks/migrate`） |
| 看板预览口 | 新建 bot → `AllocateBotPublishPort` 写入 `desk_publish_bindings`；拉桌 → 容器 `-p` 绑定该用户在本机已申请的全部口 |

机群 API：

- `GET /api/desk/nodes` — 节点列表
- `POST /api/desk/nodes` — 签发加入令牌与安装命令
- `POST /api/desk/nodes/{id}/drain` — 排水并尽量迁移
- `POST /api/desk/nodes/{id}/retire` — 退役
- `POST /api/desk/nodes/{id}/pull-image` — 拉取云桌镜像
- `POST /api/desk/desks/migrate` — 当前用户云桌迁到指定节点
- `GET /api/desk/worker/install.sh?token=` — Worker 一键安装
- `POST /api/desk/worker/register` / `heartbeat` — Worker 注册与心跳
- `GET /api/desk/worker/download` — 下载 `desk-worker` 二进制（`AUTOAI_DESK_WORKER_BIN` 或 `{WS_AGENTS_ROOT}/desk-worker-artifacts/desk-worker-linux-amd64`）

加节点：管理台「添加节点」→ 在 Ubuntu 24.04 上执行安装命令 → 节点 `ready` 后参与调度。

构建 Worker：

```bash
cd apps/server && GOOS=linux GOARCH=amd64 go build -o ../../.ws-agents/desk-worker-artifacts/desk-worker-linux-amd64 ./cmd/desk-worker
```

## 发布制品

```bash
# 1. bump apps/runtime/Cargo.toml version
bun run build:runtime   # 等价于 scripts/publish-runtime-artifact.sh（含 .json）
# 交叉编译其它平台后：
scripts/write-runtime-manifest.sh .ws-agents/runtime-artifacts/autoai-runtime-<os>-<arch>
# 同步到网关主机 runtime-artifacts（含 .json）；Host 读目录即可，无需为 sidecar 单独重启
scripts/build-runtime-android.sh   # ANDROID_NDK_HOME 指向 NDK，产出 android-arm64
```
