# 远控（rc/2）

现行实现正本。协议形态：独立 WebSocket 数据通道 + JPEG 二进制帧 + 网关按 sid 配对透传。无桌面时同一「远控」页签回退为工作环境 PTY（与堡垒「命令行」页签无关）。

## 1. 能力矩阵

| 终端 | 远控页签 | 人机表面 | AI Computer* | Agent 工具 | 其它 |
|---|---|---|---|---|---|
| Win / Mac 本机 | 有 | rc2 画面 | 有 | ListTerminals；Computer*（可 `deviceId`）；有 `cdp` 时 OpenUrl/Browser*；Bash/文件（仅会话绑定） | pty / exec / fs / … |
| Linux 桌面（平台内置 Xvfb / 用户自建 / 已有 DISPLAY） | 有 | rc2 画面 | 有 | 同上 | 同上 |
| Linux 无桌面（SSH / headless，无可用 DISPLAY） | 有 | **工作环境 PTY**（可按需挂桌面） | 无（挂桌面成功后有） | ListTerminals；Bash/文件；其它在线机有 `rc2`/`cdp` 时仍可带 `deviceId` 远控；挂桌面后本机 Computer* | pty / exec / fs / proc / search；caps 可含 `desktop` |
| Android（App） | 有 | rc2 画面 | 有 | ListTerminals；Computer*（须带 `deviceId`） | 仅 `rc2`，不是工作空间；由 Flutter App 设置开启远控 |

- 用户侧 Linux runtime（`desktop` cap、`provisionedBy=user`）：心跳自动同步载荷 `desktop-install` 并执行；装完若尚无 `rc2` 则自动 `runtime.desktop.ensure` 拉起虚拟桌面（无需点按钮）。也可 `POST /api/runtime/desktop/ensure`（`force:true` 重装）。**平台云桌面是基准，不同步、不执行该载荷。** 通用 Linux 对齐 `images/user-desktop`（Xvfb+XFCE）；`/etc/os-release` 为麒麟时用宿主 `ukui-session`（缺则 apt）写 UKUI `start-session`。远控设置里用户侧 Linux 可保留启用入口作兜底。**运行时**连不上 DISPLAY 则不建 Backend、不上报 `rc2`。
- 工作环境管理在 **插件设置 → 远控**（`x-widget: workspaces`）：添加本机/云桌面、改名/解绑；「打开远控」经 `terminals.openRemote` 开页签。助手绑定环境在新建助手 / 助手设置迁移，写入会话 `WS_WORKSPACE_DEVICE`。
- 宿主「打开远控」：插件声明 `hostEntry=remote`，且该设备在线；有 `rc2` 即可出画（含 Android 远控调试机）。工作空间另需 `workspaceOk`（`exec`/`fs`/`pty`）。无 `rc2` 且含 `desktop` 时，设置列表提供「启用桌面远控」。
- `/api/runtime/workspace` 的 `protocol` **只认**设备登记 caps：有 `rc2` → `"rc2"`，否则 `""`（插件改挂 PTY 或先 ensure）。
- `POST /api/runtime/desktop/ensure` / `GET /api/runtime/desktop/status`：透传 `runtime.desktop.*`；ensure 成功后网关补上 `rc2`。
- computer MCP 工具目录按**用户全部在线终端** caps 并集裁剪：无任一台 `rc2` 则无 Computer*；无任一台 `cdp` 则无 OpenUrl/Browser*；`ListTerminals` 始终暴露。
- Agent 远控目标：省略 `deviceId` → 会话 `WS_WORKSPACE_DEVICE`；传入 `deviceId` → 按次 Ensure 该设备（不改会话绑定、不重启 runner）。Bash/文件始终只用会话绑定 Desktop。

## 2. 架构

### 2.1 画面（rc2）

```
浏览器 desktop 插件（sdk.rcStream → 宿主 rc.attach）
  │  WS /ws/rc?deviceId=X
  ▼
网关 apps/server/internal/desktop/rc_hub.go
  │  控制面 /ws/device 下发 runtime.rc.open {sid, path}
  ▼
设备 autoai-runtime 拨入 /ws/device/rc?sid=…
  └─ apps/runtime/src/rc/  Backend：macos / windows / x11 / android
```

### 2.2 AI Computer*

```
Agent Computer* 工具
  │  网关 Desktop.ComputerAction
  │  控制面 runtime.computer.action {listApps|getState|act|dispose}
  ▼
设备 apps/runtime/src/computer/
  ├─ 控件树：AT-SPI / 窗口树 / uiautomator
  └─ 截图与键鼠 → 同一 RcHost Backend（与人机共用）
```

`act` 下发前网关 `Notify` 远控页 `control{owner:"agent"}`。

### 2.3 无桌面回退（工作环境 PTY）

```
浏览器 desktop 插件（sdk.ptyOpen → sdk.ptyStream）
  │  POST /api/runtime/pty + WS /ws/runtime/pty
  ▼
网关 PtyHub → 设备 runtime.pty.open / input / resize
```

人机 PTY 与 Agent Bash（`runtime.exec`）是独立通道，不共享同一 shell 状态。

## 3. 建链（rc2）

1. 浏览器经宿主 `rc.attach` 连 `/ws/rc?deviceId=X`（Web 登录、设备归属、caps 含 `rc2`，否则 409）。
2. 网关推 `{"type":"runtime.rc.open","sid":"…","path":"/ws/device/rc?sid=…"}`。
3. 设备用运行时 Bearer 令牌拨入 `/ws/device/rc?sid=…`；网关按连接身份核对 sid 后双向透传。
4. 10 秒内未拨入 → viewer `error{code:"device_timeout"}`。
5. 任一侧断开或 `DropStreams`（控制面断开/接管）→ 关闭该设备全部 RC pair。

## 4. 协议（rc2）

### 4.1 控制消息（JSON 文本帧）

| 方向 | 消息 | 字段 |
|---|---|---|
| 设备→浏览器 | `hello` | `v:2, os, displays:[{id,w,h,scale,primary}], caps:{video,input,clipboard}`（缺工具时 caps 如实缩小） |
| 浏览器→设备 | `start` / `config` | `display, maxEdge, fps, quality` |
| 浏览器→设备 | `stop` | — |
| 浏览器→设备 | `ack` | `seq` |
| 浏览器→设备 | `pointer` / `key` / `text` | 归一化坐标；`KeyboardEvent.code`；输入法上屏 |
| 双向 | `clipboard` | `text` |
| 网关→浏览器 | `control` | `owner:"agent"`（ComputerAct 前推送） |
| 设备→浏览器 | `error` | `code, message` |

### 4.2 媒体帧（二进制）

```
[kind u8][display u8][seq u32 BE][ts_ms u32 BE][flags u8][payload…]
kind=1 JPEG；flags bit0=关键帧
```

### 4.3 流控

设备维护在途帧：`seq - lastAck >= 2` 时跳过本次采集。连续跳帧时逐级降 **quality → fps → maxEdge**；ack 及时后反向回升。

### 4.4 AI 控制面（Computer*）

```json
{"type":"runtime.computer.action","requestId":"…","action":"getState","args":{"app":"desktop"}}
→ {"type":"runtime.computer.result","requestId":"…","ok":true,"result":{…}}

{"type":"runtime.computer.action","requestId":"…","action":"act","args":{"app":"desktop","action":"click","x":120,"y":340}}
→ {"type":"runtime.computer.result","requestId":"…","ok":true,"result":{…}}
```

截图像素坐标与 GetState 给模型看的那张图同一平面；设备端经 RcHost 换算后注入 Backend。

### 4.5 模型活会话（live）

人机 rc2 仍按浏览器 `start` 采集。模型画面是另一条通道：网关下发 `runtime.live.open`，设备拨入 `/ws/device/live?sid=`，按自己的 fps（默认 2）和长边（默认 1280）定时 `snapshot`，推 rc2 JPEG 二进制帧。网关只留最新一帧。

```json
{"type":"runtime.live.open","sid":"…","path":"/ws/device/live?sid=…","fps":2,"maxEdge":1280}
{"type":"runtime.live.close","sid":"…"}
{"type":"runtime.live.act","requestId":"…","frameTs":1200,"display":0,"spaceW":1280,"spaceH":720,"events":[{"type":"pointer","x":10,"y":20,"buttons":1}]}
→ {"type":"runtime.live.result","requestId":"…","ok":true,"dropped":false}
```

`frameTs` 早于设备上最近一次人的 pointer / key / text 时，结果 `dropped:true`，不注入。人操作时设备在这条通道上发 `{"type":"runtime.live.preempt","monoMs":…}`。`spaceW/spaceH` 是这一帧的像素，不写入 ComputerGetState 的截图坐标。

模型侧是 Qwen3-Omni 的 realtime 回合：`session.update` 把 `turn_detection.create_response` 设为 false，语音提交后先把最新一帧作为 `input_image` 再 `response.create`。生成过程中只留最新帧，这一轮结束后再送。入口 `POST /api/sessions/live?sessionId=`，工作环境取 body.deviceId 或会话 `WS_WORKSPACE_DEVICE`。`DELETE` 同一路径停止。

## 5. 各层职责

| 层 | 路径 | 职责 |
|---|---|---|
| 网关 Hub | `apps/server/internal/desktop/rc_hub.go` | sid 配对、双向透传、写锁（含 ping）、`DropDevice`、`Notify` |
| 网关 Live | `apps/server/internal/desktop/live_hub.go` | 模型画面配对、只留最新帧、`runtime.live.act` |
| 网关 Computer | `runtime_plane.go` / `desktop_session.go` | `ComputerAction`；`EnsureDesktop` / `DesktopStatus` |
| 网关 PTY | `pty.go` / `pty_http.go` | 工作环境交互壳创建与中继 |
| Runtime | `apps/runtime/src/rc/` + `computer/` + `desktop_session.rs` | 人机协议壳 + Computer* + Backend；Linux 起 Xvfb 与 XFCE |
| 宿主 | `rc.attach` / `pty.*` / `desktop.ensure` | 代开画面流、PTY 或启用桌面 |
| 插件 | desktop `ui/` | `protocol===rc2` → canvas；否则 → 可「启用桌面」或 `pty-view.js` |
| Agent 工具 | `tools.FilterRemoteByCaps` / `resolveDesktop` | 按用户在线 caps 并集裁剪目录；`deviceId` 按次选机 |

## 6. 验收

- Win / Mac / Linux 有桌面工作环境：`protocol:"rc2"`，远控出画可点，Computer* 可用。
- Linux 无桌面：列表可「打开远控」、workspace `protocol:""`、页签出工作环境 shell；caps 无 `rc2`；Agent 工具列表无 Computer/Browser。
- Linux headless：启用桌面 → 用户目录解压 xvfb 与 XFCE → caps 含 `rc2` → 远控出画为 XFCE 桌面；Computer* 可用。
- 控制面断开：远控会话随 `DropStreams` 关闭。
- 手工验收：在工作台「远控」页签按上述场景逐项检查；技能正本在 desktop 插件 `skills/desktop/SKILL.md`。
