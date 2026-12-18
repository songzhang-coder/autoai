# autoai 架构

本文描述仓库当前的运行时拓扑、数据流与目录映射，便于二次开发与部署时快速定位代码。文中路径均对应本仓库实际目录；协议细节见 [ws-v4-protocol.md](ws-v4-protocol.md)、[remote-control-v2.md](remote-control-v2.md)、[plugin-kernel.md](plugin-kernel.md)、[runtime-host.md](runtime-host.md)。

## 1. 总览

autoai 是「WebSocket 网关 + 无头执行端」的结构：浏览器/Flutter 客户端连网关的 `/ws` 走会话与模型调用；每台工作环境跑一个 `autoai-runtime` 进程，出站连网关的 `/ws/device`，承接终端、文件、桌面与远控数据面。网关是唯一持久化与鉴权入口，runtime 不直接连数据库、不接受公网入站。

```mermaid
flowchart LR
  subgraph Clients[客户端]
    Web["Web 工作台<br/>apps/web<br/>React + Vite"]
    Mobile["Flutter 客户端<br/>apps/mobile<br/>Android 优先 / iOS 预留"]
    Browser["浏览器 / 桌面窗口<br/>（远控画面，WebRTC/CDP）"]
  end

  subgraph Gateway[Gateway · Go · apps/server]
    WS["/ws · /ws/voice<br/>channel / session"]
    API["/api/*<br/>auth · bots · sessions<br/>plugins · runtime"]
    Access["access 鉴权<br/>Web / Runner / Runtime 令牌"]
    Kernel["kernel 插件内核<br/>env · events · grants · executor"]
    AgentLoop["agentloop<br/>openai / anthropic"]
    ACP["runner<br/>Cursor ACP"]
    Registry["desktop 设备注册表<br/>rt-* / 远控 / PTY"]
    LinuxHost["linuxhost<br/>容器与 Worker 编排"]
  end

  DB[("PostgreSQL<br/>schema agent<br/>schema taskindex")]
  Runtime["autoai-runtime · Rust<br/>apps/runtime<br/>exec/fs/pty/proc/search<br/>computer/rc/audio/cdp"]
  Plugin["插件仓库 / 插件包<br/>packages/plugin-contract<br/>packages/plugin-sdk"]
  LLM["模型服务<br/>OpenAI / Anthropic 兼容<br/>或 Cursor CLI(ACP)"]

  Web -->|HTTPS + WS| WS
  Web -->|HTTP API| API
  Mobile -->|HTTPS + WS| WS
  WS --> Access
  API --> Access
  Access --> Kernel
  WS --> AgentLoop
  WS --> ACP
  API --> Registry
  Kernel --> DB
  AgentLoop --> DB
  Registry --> DB
  LinuxHost --> Registry
  AgentLoop -->|模型请求| LLM
  ACP -->|agent acp| LLM
  Runtime -->|出站 /ws/device| WS
  Registry -->|runtime.* 请求 / 结果| Runtime
  Runtime -->|PTY / 文件 / 屏幕 / 输入| Browser
  Kernel --> Plugin
```

要点：

- **两条 WebSocket 面**：浏览器/Flutter 的 `/ws`（会话、`prompt`、事件流、可选 `channel=mobile`）与 runtime 的 `/ws/device`（设备登记、`runtime.*` 请求/结果、远控信令）；语音另有 `/ws/voice`。见 `apps/server/internal/gateway/`（`gateway.go`、`device_ws.go`、`voice_ws.go`）与 `apps/server/internal/access/`。
- **网关是唯一状态源**：会话、助手（bot）、已装插件、设备与凭据都在 PostgreSQL 的 `agent` / `taskindex` 两个 schema，迁移内嵌在 `apps/server/internal/migrate/`（Go 二进制启动时自动执行）。
- **runtime 无入站端口**：设备 `deviceId` 由 runtime 自算（`rt-` + 机器标识哈希前 16 位 hex），首次 `device.register` 绑定令牌；网关通过已建立的反向连接下发请求。详见 [runtime-host.md](runtime-host.md)。
- **无遥测**：OpenTelemetry / GrowthBook / Sentry 等出站链路已移除或桩实现，默认部署不上报使用数据。

## 2. 组件与代码位置

| 层 | 组件 | 路径 | 职责 |
|---|---|---|---|
| 客户端 | Web 工作台 | `apps/web/src/`（`app/`、`pages/`、`features/{chat,workbench,plugin-center,plugin-host,plugins,help,desktop-chrome}`、`shared/`） | 会话聊天、助手与插件设置、文件页签、远控工作区、内置帮助 |
| 客户端 | Flutter 客户端 | `apps/mobile/lib/`（`chat/`、`api/`、`auth/`、`runtime/`、`settings/`） | Android 优先的助手主会话聊天；设置页开启远控后由前台服务内嵌 runtime 上报 |
| 网关 | 进程入口 | `apps/server/cmd/agent/main.go` | 装配模块、迁移、HTTP/WS 服务 |
| 网关 | 领域模块 | `apps/server/internal/{auth,bots,session,desktop,runtimepkg,channel}/module.go` | 各自注册 `/api/*` 路由；`access.Handle` 统一判定 Web / Runner 身份 |
| 网关 | 通道与会话 | `apps/server/internal/{channel,gateway,session,agentloop,runner}` | `/ws` 消息循环、助手主会话、AgentLoop 与 Cursor ACP 两条模型基座 |
| 网关 | 插件内核 | `apps/server/internal/kernel/`（`env`、`events`、`grants`、`executor`、`resolve`、`prompt_sections`、`memory_layers`） | 只提供机制：环境变量、事件、授权、动作进程协议；插件语义在仓库侧 |
| 网关 | 插件后端 | `apps/server/internal/{plugincontract,plugingit,runtimepkg}` | 契约校验、GitLab 插件商店/安装/对齐、用户环境与工作区 API |
| 网关 | 设备与远控 | `apps/server/internal/desktop/`（`devices`、`manager`、`pty*`、`rc*`、`live*`、`cdp_relay`、`runtime_install`） | 设备注册表、终端、远控信令、CDP 中继、安装脚本生成 |
| 网关 | 容器/Worker | `apps/server/internal/linuxhost/` | 云桌面容器与物理 Worker 的编排、发布、回收 |
| 执行端 | 无头 runtime | `apps/runtime/src/`（`exec.rs`、`fs.rs`、`pty.rs`、`proc.rs`、`search.rs`、`shell.rs`、`git_tool.rs`、`computer/`、`rc/`、`audio/`、`cdp.rs`、`chrome.rs`、`cursor_agent.rs`、`update.rs`） | 数据面工具、桌面输入/截图、WebRTC 远控、自更新 |
| 共享包 | 插件契约 / SDK | `packages/plugin-contract/`（`schemas/`、`src/generated.ts`）、`packages/plugin-sdk/`（`src/protocol.ts`、`events.ts`、`channel.ts`） | JSON Schema 生成 Go/TS 类型与前端 SDK |
| 分发 | 启动器包 | `packages/agent/`、`packages/agent-linux-x64/` | RPM 安装布局的 `agent` 启动器与 Linux x64 网关二进制 |

## 3. 一次会话请求的数据流

```mermaid
sequenceDiagram
  participant U as Web / Flutter
  participant G as Gateway (/ws, /api)
  participant K as kernel + agentloop
  participant R as autoai-runtime (/ws/device)
  participant D as PostgreSQL
  participant L as 模型服务

  U->>G: WS prompt（sessionId）
  G->>D: 读取会话 / 助手 / 已装插件 / 环境变量
  G->>K: 解析插件 Bundle（env · MCP · skills）
  K-->>G: 系统提示与工具集
  G->>L: 流式模型请求（AgentLoop 或 Cursor ACP）
  L-->>G: 文本 / 工具调用
  G->>R: runtime.* 请求（exec / fs / pty / computer …）
  R-->>G: runtime.*.result
  G->>D: 写入事件与 usage
  G-->>U: 增量文本与事件（时间线）
```

- 会话与助手：`GET/POST/DELETE /api/sessions`、`/api/bots`（`apps/server/internal/{session,bots}`）；助手一行绑定一条活会话，长任务会话写同一个 `sessions.bot_id`。
- 模型基座：`LLM_PROVIDER=openai|anthropic` 等走进程内 `agentloop`；`cursor` 走 `runner` 直连本地 `agent acp`。默认模型缺少 `LLM_API_KEY`/`LLM_AUTH_TOKEN` 时启动阶段即报错，不会等到上游 401（`apps/server/internal/kernel/model.go`）。
- 插件内核：`kernel.Bundle` 汇总插件@commit、授权、订阅表；环境变量、事件、动作进程与终端工具共用同一份解析结果与 `Bundle.Allow` 判定（详见 [plugin-kernel.md](plugin-kernel.md)）。

## 4. 执行端与远控

```mermaid
flowchart TB
  subgraph RT[autoai-runtime]
    Dev["device.register / 心跳"]
    Data["数据面<br/>exec · fs · pty · proc · search · git"]
    Desk["桌面面<br/>computer（X11/CDP/Windows/macOS/Android）"]
    RC["远控面<br/>rc2 信令 + WebRTC（H.264 / 截图）"]
    Aud["音频<br/>audio（cpal）"]
  end
  GW["Gateway<br/>desktop 模块"]
  U["浏览器 / Flutter 远控页"]

  Dev <-->|/ws/device| GW
  GW -->|runtime.* 请求| Data
  GW -->|runtime.* 请求| Desk
  RC <-->|SDP / ICE（经网关信令）| GW
  RC <-->|媒体流| U
  Aud <-->|loopback 数据| GW
```

- 运行环境接入方式（平台内置 Ubuntu 云桌面、本机、Android App、SSH 主机）与 `deviceId` 规则见 [runtime-host.md](runtime-host.md)；远控协议与 v2 媒体路径见 [remote-control-v2.md](remote-control-v2.md)。
- 安装脚本由网关按用户令牌生成（`/api/runtime/install.sh`、`install.ps1`），Linux/macOS/Windows 分支都支持 `--no-restart` / `--dry-run` / 独立 `--config`，只按 pidfile 与 `AUTOAI_CONFIG` 精确停止本配置的旧进程（`apps/server/internal/desktop/runtime_install.go`）。
- runtime 配置优先级 `--config` > `AUTOAI_CONFIG` > `~/.autoai/config.json`，`--no-env-overrides` 可忽略继承的 `AUTOAI_*`，避免并行实例顶掉宿主 workspace。

## 5. 插件与 Agent 包

```mermaid
flowchart LR
  Repo["插件仓库（每个插件一个）<br/>skills/ · .mcp.json · views/ · ui.json · env.schema"]
  Contract["plugin-contract<br/>schemas → generated.ts / Go"]
  SDK["plugin-sdk<br/>protocol · events · channel"]
  Kernel["kernel<br/>resolve · env · events · grants · executor"]
  Web["Web 宿主<br/>plugin-center / plugin-host"]
  Agent["Agent 进程<br/>agentloop / cursor-acp"]

  Repo -->|声明文件| Contract
  Contract --> Kernel
  SDK --> Web
  SDK --> Repo
  Kernel -->|Bundle：env · MCP · skills| Agent
  Kernel -->|RPC / 事件| Web
```

- 插件给模型的贡献只有三种：环境变量、MCP、技能；给界面的贡献是 `views`、会话字段、设置表单、动作与事件订阅。
- 已装插件以数据库 `bot_plugins` 为唯一来源；插件文件是终端工作空间里的 git 克隆，路径由内核生成一次（`autoai-plugins/<botId>/<name>`）。
- `packages/agent` 是 RPM 安装布局里的 Node 启动器（`bin/agent.js`），源码运行直接用 `apps/server` 编出的 `agent-go`；`packages/agent-linux-x64` 承载 Linux x64 二进制。

## 6. 构建与发布流水线

```mermaid
flowchart LR
  Src["源码"] --> BW["bun run build:web<br/>scripts/build-web.ts"]
  Src --> BS["bun run build:server<br/>scripts/build-server.ts"]
  Src --> BR["bun run build:runtime<br/>scripts/publish-runtime-artifact.sh"]
  BW --> DW["dist/web"]
  BS --> DS["dist/server/agent-go"]
  BR --> DR["runtime-artifacts/autoai-runtime-&lt;os&gt;-&lt;arch&gt;"]
  DW --> PKG["安装布局 / RPM 启动器<br/>packages/agent*"]
  DS --> PKG
  DR --> INST["/api/runtime/download<br/>安装脚本下发"]
  PKG --> CI["GitHub Actions<br/>ci.yml · flutter.yml"]
  CI --> Rel["Release 产物"]
```

- 构建脚本：`package.json` 的 `build:web` / `build:server` / `build:runtime`（`scripts/build-*.ts`、`scripts/publish-runtime-artifact.sh`），另有 `scripts/deploy.ts`、`scripts/deploy-test.sh` 与 `deploy/gitlab/docker-compose*.yml` 供部署环境使用；云桌面/麒麟镜像脚本在 `images/`、`scripts/build-*-desktop.sh`。
- CI：`.github/workflows/ci.yml`（gitleaks、Go、Web、Rust runtime）与 `.github/workflows/flutter.yml`（`apps/mobile/**` 变更时跑 Flutter 测试与 debug APK）。
- 运行时依赖：Go 1.26+、Bun ≥ 1.3.11、Rust 1.96+（编 runtime）、PostgreSQL 14+；Linux 编 runtime 还需 C/C++ 工具链、`pkg-config`、ALSA 头文件与 `libstdc++-11-dev`（详见 [README](../README.md#环境要求)）。

## 7. 目录速查

```
apps/server/cmd/agent/        # 网关入口（agent-go）
apps/server/cmd/desk-worker/  # 物理 Worker 上的 desk-worker
apps/server/internal/         # auth bots session channel gateway agentloop runner
                              # kernel plugincontract plugingit runtimepkg desktop
                              # linuxhost live voice gitlab install migrate common
apps/web/src/                 # React 工作台（features/* 按业务分块）
apps/runtime/src/             # Rust 无头执行端（数据面 + 桌面 + 远控 + 音频）
apps/mobile/lib/              # Flutter 客户端
packages/                     # plugin-contract plugin-sdk agent agent-linux-x64
scripts/                      # 构建、部署、镜像与 runtime 制品脚本
images/                       # 云桌面 / 麒麟镜像构建
deploy/gitlab/                # GitLab 部署 compose 示例
docs/                         # 协议、插件内核、远控与运行环境文档
```

## 8. 相关文档

- [ws-v4-protocol.md](ws-v4-protocol.md) / [ws-v3-protocol.md](ws-v3-protocol.md)：客户端与网关的 WebSocket 协议
- [http-api-standard.md](http-api-standard.md)：HTTP API 约定
- [plugin-kernel.md](plugin-kernel.md)：插件内核不变式、环境变量/事件/授权
- [remote-control-v2.md](remote-control-v2.md)：远控 v2 信令与媒体
- [runtime-host.md](runtime-host.md)：运行环境接入、设备身份与安装脚本
- [cursor-acp.md](cursor-acp.md)：Cursor ACP 基座
- [sso-oidc.md](sso-oidc.md) / [google-login.md](google-login.md)：登录方式
