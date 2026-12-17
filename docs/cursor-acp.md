# Cursor ACP 基座

会话活跃服务商协议为 `cursor` 时，Go gateway 在会话**当前工作空间**（Linux 工作环境 / 本机 / SSH 终端）经 `autoai-runtime` 启动 `cursor-agent acp` 作为 ACP Agent；openai/anthropic 等走进程内 [AgentLoop](../internal/agentloop/)。

## 前置依赖

Cursor CLI **由部署方或首次启用时自动安装**，本仓库不附带其二进制。未安装且自动安装失败时，openai / anthropic 等 **AgentLoop 仍可用**；仅协议选 `cursor` 的会话无法启动 ACP runner。

网关只调用统一接口 `Desktop.EnsureCursorAgent` → `runtime.cursor.ensureAgent`（设备须声明 `cursor` 能力）。平台内置 Linux 与用户自建本机/SSH 同一路径；探测与官方安装都在各平台 `autoai-runtime` 内完成。发消息前先 `Ensure` 再 `Provision`（GitLab 插件供给），PTY 等只 `Ensure`。

1. 在模型服务商设置中配置 **User API Key**（`apiKey`，或以 `crsr_` 开头的 `authToken`）。
2. 协议类型选择 **cursor（ACP 基座）**，并配置至少一个模型 ID。

## 配置

服务商条目示例：

```json
{
  "id": "cursor-main",
  "provider": "cursor",
  "baseUrl": "",
  "apiKey": "<CURSOR_API_KEY>",
  "models": [{ "id": "composer-2" }],
  "defaultModel": "composer-2"
}
```

- `baseUrl` 对 cursor 可选（ACP 不走 HTTP Transport）。
- 每轮 prompt 由内核 `BuildRuntimeSpec` 生成运行时输入，`Model.Protocol` 为 `cursor` 时走本基座；运行时输入（环境与模型）变化时重启 runner。
- 未配置 `apiKey` / `authToken` 时，内核报模型绑定无效，会话不启动。

认证策略：

- 只认会话模型绑定里的 Key/Token，扣对应账号额度。
- 网关用 Key 调用 Cursor `auth/exchange_user_api_key` 换 token；落盘与进程环境经 `Desktop.PrepareCursorAuth` → `runtime.cursor.prepareAuth` 由执行目标 runtime 按本机约定完成：
  - Linux：`XDG_CONFIG_HOME=…/.autoai/cursor/config` + `cursor/auth.json`
  - macOS：隔离 `HOME=…/.autoai/cursor/home` + `AGENT_CLI_CREDENTIAL_STORE=file` + `$HOME/.cursor/auth.json`（CLI 不认 XDG，默认走钥匙串）
  - Windows：`APPDATA=…/.autoai/cursor/config` + `Cursor/auth.json`
  - 各平台另注入 `CURSOR_AUTH_TOKEN`（accessToken）
- cursor-agent 进程环境 = 运行时输入的 `Env`（插件路径与平台 origin 换成终端内可达值）再合并 runtime 返回的鉴权环境；模型凭据只进 `auth.json` / `CURSOR_AUTH_TOKEN`。
- 跳过 `authenticate(cursor_login)`。Key 无效时会直接报错（如 `Invalid User API Key`），而不是含糊的 Internal error。
- runtime 同步写入 `cli-config.json` 的 `network.useHttp1ForAgent=true`，避免出口抖动导致 HTTP/2 PING timed out。

## 运行时差异

| 能力 | openai / anthropic（AgentLoop） | cursor（ACP） |
|------|----------------------------------|---------------|
| 执行进程 | 进程内 Go AgentLoop | 当前工作空间终端内 `cursor-agent acp` |
| LLM | Go HTTP 客户端 | Cursor 侧模型 |
| 项目 cwd | 会话 `CWD`；缺则 `oper`（用户目录根） | 同上 |
| 提示词 | 插件提示词贡献与会话环境段并入系统提示词 | 同一段加在每轮 prompt 文本前 |
| Skill / MCP | 运行时输入的技能与插件 MCP | 同一份写到 `{cwd}/.cursor/skills/` 与 `mcp.json`；另写 Host 页签 MCP `autoai-host` |
| Host 工具 | 平台 MCP `autoai-host`（裸名）：`OpenUrl` / 插件 runtime 动作工具 `plugin__<插件>__<动作>` | 同一 MCP 经明文 HTTP `POST /api/mcp/host`（会话头） |
| Channel 入站 | 是 | 不投递 |
| 运行中纠正 | `Steer` 缓冲，下一轮模型调用前注入 | 同一进程再写一帧 `session/prompt`；旧帧 cancelled 不收口；立刻回显用户气泡。`abort` 才发 `session/cancel` |

握手：`initialize` →（若有已保存的 Cursor sessionId）`session/resume` / `session/load` → 否则 `session/new` → 可选 `session/set_config_option(model)`。

会话的全部 MCP 经 `session/new`（及 resume/load）的 `mcpServers` 交付：平台 `autoai-host`（Emit）与插件远程 server（如 `autoai-computer`）。Cursor 写入 `dynamic_tool_namespaces` 的 MCP 工具总数约 ≤9。启动带 `--approve-mcps`。`AUTOAI_HTTP_ORIGIN` 来自安装配置。Cursor 须在 `initialize` 声明 `mcpCapabilities.http`，否则会话启动报错。技能写进 `{cwd}/.cursor/skills/`。

动作工具一律在工作空间执行插件脚本（`Manager.CallHostTool`），不依赖页面在线。表单类动作经 `plugin.call` 推给宿主表单槽；其余动作不自动开页签。

会话连续性：

- 首次 `session/new` 成功后，将 Cursor `sessionId` 与 MCP 目录指纹落盘到 `{WS_AGENTS_ROOT}/cursor-sessions/<autoaiSessionId>.json`。
- **MCP 目录变更**（例如新挂上 `autoai-computer`）时跳过 resume/load，走 `session/new`，重建模型工具表。
- **`SESSION_KEEPALIVE` 开着时复用同一 ACP 进程**。下一轮 `ensureCursorBackend` 读本进程 accessToken 的 `exp`，距过期不足 5 分钟则重新换票、经 runtime `prepareAuth` 写 `auth.json`、起新进程，优先 `session/resume`，失败再 `session/load`。读不出 `exp` 时按换票后 50 分钟续期。普通会话每轮结束后关闭，下一轮同样换票起进程。
- 进程带环境变量 `AUTOAI_ACP_SESSION=<autoaiSessionId>`；启动前、关闭后与设备重连时按该标记清扫残留，防止泄漏。
- 用户点中断：对 Cursor 只发 `session/cancel` 并软等待收口，**默认不 Kill**；超时仍 Kill，下次 prompt 走 resume/load。
- 删除 AutoAI 会话时清除对应映射文件。

## 方言拆分（Go runner）

- ACP **传输层**：[`Process`](../internal/runner/process.go)（stdio JSON-RPC、CallStream、进程生命周期）。
- **默认方言**：[`processDialect`](../internal/runner/ts_dialect.go) — 测试/假 ACP；产品非 Cursor 不 spawn。
- **Cursor 方言**：[`cursorDialect`](../internal/runner/cursor_dialect.go) — permission 自动 allow、`cursor/*` 扩展、ask 挂起、软取消。
- 选型仍由服务商协议决定（`resolveRunnerKind` → `BackendAgentLoop` / `BackendCursorACP`）；前端 WS 协议不变。

## 事件映射

- 标准 `session/update`（`agent_message_chunk` / `tool_call` 等）→ WS v3：文本与工具写入 `conversation.delta`（含 `tool_use` / `tool_result`），进度另推 `tool.progress`。
- 浏览器 prompt 先落 user `message_added`，再映射助手/工具，保证时间线顺序。
- `session/request_permission`：Cursor 基座下 **自动批准**（不弹前端确认框）。
- `session/prompt` 的 `stopReason` → 合成 `turn.terminal`（仅 Cursor 基座）。
- `cursor/task` → `run.lifecycle`。
- `cursor/ask_question`：与 `Reply type=form` 同形——`decide.add` 登记 + `channel.reply` 出表，随即回 Cursor `outcome.cancelled` 结束本轮；用户在 IM / 通道作答后经 `form_answer` / wake 续跑。
- `cursor/create_plan` → 挂起并归一化为 `permission.request`（`toolName=CreatePlan`）：打开 `.plan/*.md` + Build/拒绝。Build → `outcome.accepted` 并切回 Agent；拒绝 → `outcome.rejected`（须为官方 outcome 嵌套形状，勿回 `{accepted:true}`，否则 Cursor 会挂起）。

## 切换回 AgentLoop

Composer 改选 openai/anthropic 等非 cursor 服务商即可；下次 prompt 走进程内 AgentLoop，不再拉起 Cursor ACP。
