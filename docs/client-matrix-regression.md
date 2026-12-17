# Web + runtime 回归清单

目标：浏览器 Host + Flutter 客户端 + 无头 `autoai-runtime`。业务在 Host JS / 移动聊天壳 + 网关；执行在 runtime（Linux 工作环境 / 本机安装 / SSH / App 内嵌远控）。

## 目标不变式

```text
插件页 (SDK)
    │ host.* RPC
    ▼
Host JS（apps/web）
    │ 组装网关帧 / 调 HTTP / 浏览器 WebSocket（含 /ws/rc）
    ▼
网关 + 插件动作信封
    │ runtimePlane /ws/device
    ▼
autoai-runtime（exec/fs/pty/rc/computer）
```

相关真源见 [docs/runtime-host.md](runtime-host.md)、[docs/plugin-kernel.md](plugin-kernel.md)、[docs/remote-control-v2.md](remote-control-v2.md)。

## 必过项

| ID | 验证点 | 通过标准 |
|---|---|---|
| R0 | `bun run build:web` / `build:server` | 构建成功 |
| R1 | 浏览器登录 → 工作环境列表（「新建助手」弹窗，或助手设置 →「插件设置」→「远控」）有 Linux 工作环境 | 可绑定、会话工具可用 |
| R2 | 「添加本机」→ 复制命令 → 安装 runtime | 终端变在线，可绑定 |
| R3 | 「添加本机」→ 复制 Linux 命令到 SSH 目标机执行 | Linux 主机上线并可绑定 |
| R4 | Linux 工作环境远控 | `/ws/rc` 可看可操作 |
| R5 | 本机 macOS/Windows 远控（已装 runtime） | 上报 `rc2` 后远控可用 |
| R6 | 插件动作 / PTY / 文件 | 绑本机或Linux 工作环境后跑通 |
| R7 | Flutter App 登录 → 助手主会话收发 | 与 Web 同一 `bots.session_id` 可见 |
| R8 | App 设置开启远控 | 终端列表设备在线且含 `rc2`；Web 可打开远控 |

## 客户端

- Flutter：`apps/mobile`（Android 可装；iOS target 聊天共用，runtime 宿主为 stub）
- 执行面仍为无头 `autoai-runtime`（App 内嵌或桌面/SSH 安装）
