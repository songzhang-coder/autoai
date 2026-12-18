# autobot v0.2.1 发布介绍（公开版）

> 面向社区与外部渠道的公开介绍稿。所有链接指向公开仓库 <https://github.com/songzhang-coder/autobot>。

## 中文

**autobot 是把 Agent 工作环境搬回你自己手里的开源自托管方案。** 以 Go WebSocket 网关（`agent-go`）为核心，配套 React Web 工作台与 Rust 无头执行端 `autoai-runtime`，支持 OpenAI/Anthropic 兼容 AgentLoop、Cursor ACP、远程 MCP/插件与本机/SSH/云桌面执行环境；出站遥测已移除或桩化，模型 Key 由你自己掌握。

### v0.2.1 亮点

- **本地登录零配置**：`WS_LOCAL_LOGIN=1` 启动时自动创建/刷新本地开发会话并提示仅限本机，不再手工 `psql`。
- **模型设置 UI + provider API（热生效）**：独立「模型设置」与助手设置「模型」页签支持服务商增删改、默认切换、连通性测试；数据库默认优先于 `LLM_*`，切换无需重启网关；密钥永不回显。
- **`/settings/models` 深链**：直接访问或刷新可打开模型设置弹窗；gateway 新增安全 SPA fallback（API/缺失资源/路径穿越仍 404）。
- **首登 Onboarding**：空工作台三步引导（配置模型 → 添加本机工作环境/新建助手 → 发第一条消息），「添加本机」可直接拿到带安全提示的安装命令。
- **Docker Compose 一键体验**：`docker compose up --build` 启动网关 + PostgreSQL（仅本机体验 `WS_LOCAL_LOGIN=1`，生产请关闭）。
- **`scripts/quickstart.sh`**：一条命令完成依赖检查、本地开发 PostgreSQL、按需构建、启动与登录/模型提示。
- **UI 截图与文档**：首次引导、模型设置、添加服务商截图（`docs/images/`）；架构、路线图、模型配置与密钥加密设计文档。

### 快速开始

```bash
git clone https://github.com/songzhang-coder/autobot.git
cd autobot
./scripts/quickstart.sh
```

或 Docker：`docker compose up --build`（访问 `http://127.0.0.1:8765/`）。

## English

**autobot is an MIT-licensed, self-hosted agent workspace** built around a Go WebSocket gateway, a React workbench, and a Rust headless runtime. It supports OpenAI/Anthropic-compatible AgentLoop and Cursor ACP backends, remote MCP/plugins, and local/SSH/cloud-desktop execution environments, with telemetry removed or stubbed and your own model keys kept under your control.

### v0.2.1 highlights

- **Zero-config local login**: `WS_LOCAL_LOGIN=1` auto-provisions the local development session with a clear warning; no manual `psql` needed.
- **Model settings UI + provider API with hot switching**: create/edit/delete providers, set a default, and test connectivity; a database default overrides `LLM_*` without restarting the gateway, and secrets are never returned by the API or written to logs.
- **`/settings/models` deep link**: opens the standalone model settings dialog directly; the gateway now serves a safe SPA fallback for frontend routes while keeping `/api/*`, missing assets, and traversal attempts at 404.
- **First-run onboarding**: a three-step card on the empty workbench (configure model → add a local work environment / create an assistant → send your first message), including direct install-command generation with `--no-restart` safety guidance.
- **Docker Compose quick start**: `docker compose up --build` runs gateway + PostgreSQL for a local demo (disable `WS_LOCAL_LOGIN` for production).
- **`scripts/quickstart.sh`** for one-command local setup, plus UI screenshots and docs (architecture, roadmap, model configuration, provider secret-encryption design).

### Quick start

```bash
git clone https://github.com/songzhang-coder/autobot.git
cd autobot
./scripts/quickstart.sh
```

Or with Docker: `docker compose up --build` and open `http://127.0.0.1:8765/`.

Repo: https://github.com/songzhang-coder/autobot
