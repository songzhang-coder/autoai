# WS v3 协议文档（已废弃）

**已硬切至 [ws-v4-protocol.md](ws-v4-protocol.md)。** 下文仅作历史对照，实现与客户端不再支持 `protocolVersion: 3`。

---

本文档曾定义 WebSocket v3 事件协议与父子进程通信协议（ACPX）。

## 1. 设计目标

- 单一事件信封：所有下行事件统一为 v3 envelope。
- 可去重：每条事件带 `eventId`。
- 可排序：同一个 `runId` 内使用单调递增 `seq`。
- 可收敛：每个 turn 必须出现 `turn.terminal` 终态事件。
- 可回放：历史 UI 经 HTTP 读 legacy transcript 即时转 v3；WS 仅承载实时事件。
- 一条会话通道：`/ws` 同时接受 Cookie（`channel=web` / `channel=mobile`）与 Runner（`?channel=<名>`）；登记后按 listen 收全量信封。

## 1.1 通道登记

拨 `/ws`：

- Cookie 登录：默认 `channel=web`；Flutter 客户端用 `channel=mobile`（帧语义与 web 相同，正文原文）。
- Runner：请求头 `X-AutoAI-Session-Id`，查询参数 `channel` 必填；`listen=*` 收该用户全部会话。

连上后首包 `channel.ready`：`{userId, connectionId, channel, user?, contributions?}`。

上行与 web 同一套：`listen` / `unlisten`（`sessionId` 为 `*` 时全量）、`prompt`、`abort`、`permission.response`、`plugin.action`。发 `prompt` 即开口，正文原文。listen 命中的连接收到该会话全部信封类型（含 `query.progress`、`permission.request`、`plugin.call`、`session.env.changed`）。

消息处理入站：`POST /api/channel/ingress` `{channel, text, plain?, sessionId?}`。`plain` 为真时正文原文进助手。

## 2. v3 统一事件信封

所有 WS 下行事件均使用以下结构：

```json
{
  "protocolVersion": 3,
  "eventId": "uuid",
  "sessionId": "uuid",
  "turnId": "uuid-or-init",
  "runId": "main-or-uuid",
  "seq": 1,
  "ts": "2026-04-27T08:00:00.000Z",
  "kind": "snapshot | delta | terminal",
  "type": "session.meta | session.ready | session.error | query.progress | conversation.delta | run.lifecycle | turn.terminal",
  "data": {},
  "artifacts": {
    "requestLogRelPath": "session_request.jsonl",
    "toolResultRelPaths": ["session/tool-results"]
  }
}
```

字段约束：

- `protocolVersion`：固定为 `3`。
- `eventId`：全局唯一，用于幂等去重。
- `runId` + `seq`：同 run 内严格递增排序键。
- `kind`：语义分层，`snapshot`（快照）、`delta`（增量）、`terminal`（终态/错误）。
- `artifacts`：可选，用于定位请求日志与工具产物目录。

## 3. 事件类型与语义

### 3.1 会话生命周期

- `session.meta`（`snapshot`）
  - 附着首包：sessionId、env、历史首屏 `messages[]`（`hasMore` / `nextBefore`）、`sessionUsage`，
    以及当前 turn 运行态 `running`（运行中另带 `phase`、`toolName`）。客户端以首包覆盖本会话状态，
    首包之前到达的实时事件排在首包之后按序应用。
- `session.ready`（`snapshot`）
  - 会话可接收 prompt 的就绪信号。
- `session.error`（`terminal`）
  - 协议错误、参数错误、子进程错误、解码错误等统一错误出口。
  - `data` 固定为 `{ "error": true, "message": "..." }`（与 REST 错误字段对齐）。

### 3.2 查询与执行过程

- `query.progress`（`delta`）
  - 查询阶段进度（`data.phase`）。
- `conversation.delta`（`delta`）
  - 消息增量动作，不再依赖全量 messages 推断行为。
  - `data.action` 可为：
    - `message_added`
    - `message_updated`
    - `message_removed`
    - `tool_call`
    - `tool_result`
    - `message_completed`
  - `data.index` 为消息索引，`data.message` 为可选消息体。
- `run.lifecycle`（`delta` 或 `snapshot`）
  - 运行态信号，例如 `notification`、`stderr`、`exit` 等；不进入聊天时间线。

### 3.3 turn 终态

- `turn.terminal`（`terminal`）
  - 终态必须扁平结构，不允许嵌套 `payload`。
  - `data.status`：`resolved | failed | cancelled`
  - 可选：
    - `data.resultText`：成功收敛文本（供渠道等下游；**不**作为聊天时间线正文）
    - `data.reason`：失败/取消原因

## 4. 上行控制消息（父进程 -> 子进程）

`dispatchWsSessionMessage` 当前支持以下类型：

```json
{ "type": "init", "workspaceDir": "/abs/path", "sessionId": "uuid?", "agent": "name?", "wsAgentsRoot": "/abs/path?", "modelOverride": "model?", "envOverrides": { "K": "V" }? }
```

```json
{ "type": "prompt", "text": "用户输入" }
```

```json
{ "type": "abort" }
```

```json
{ "type": "reloadAgentPrompt" }
```

约束：

- 非法 `type` 统一返回 `session.error: unsupported message type`。
- `init` 缺少 `workspaceDir` 报错。
- `prompt` 缺少 `text` 报错。
- 会话已有活跃回合时再发 `prompt`：**纠正（steer）**。agentloop 把正文注入当前 turn，等当前工具/模型边界后带进下一轮调用；Cursor ACP 在同一 `cursor-agent acp` 上再写一帧 `session/prompt`（上一帧收成 cancelled，带着新字重规划），立刻回显用户气泡。都不打断、不占新门闩、不发 `session/cancel`。空闲时立刻开一轮，无持久化发送队列。
- `abort` 硬停当前 turn，与纠正分开；必须立即生效。

## 5. ACPX 父子进程帧协议

父子进程 stdin/stdout 使用 ACPX 二进制帧封装 JSON：

- Magic：`ACPX`（4 字节）
- Version：`1`（1 字节）
- Header 长度：`12` 字节
- Payload 长度字段：4 字节（大端）
- 最大负载：`16MB`

错误处理：

- `invalid magic`：清空缓冲并报错。
- `unsupported version`：清空缓冲并报错。
- `payload too large`：清空缓冲并报错。
- `json parse failed`：清空缓冲并报错。

## 6. 排序、幂等与收敛规则

- 客户端去重键：`eventId`。
- 客户端排序键：先按 `runId` 分流，再按 `seq` 升序处理。
- 每个 turn 应等待 `turn.terminal` 作为本轮结束标志。
- 聊天正文只来自 `conversation.delta`；`turn.terminal` 只表示结案（status / reason / sessionUsage），`resultText` 供渠道等下游使用，不渲染为聊天气泡。

## 7. 持久化与历史回放

- `agent-runtime/{agent}/session/{sessionId}.jsonl` 仅保存 **legacy transcript**（`type=user|assistant` 等），**不写入** `protocolVersion:3` 行。
- 模型上下文与子进程 resume 均通过 `loadConversationForResume` 读取同一 jsonl。
- 历史 UI 回显（compact）：`GET /api/sessions/replay?agent=…&sessionId=…&compact=1`
  - 响应只有 `messages[]`（有序终态快照）+ 可选页级 `contextUsage`；**不含** `envelopes`。
  - 客户端按数组顺序 `placeAt`；`index` 仅对齐实时 run buffer，不是 delta 回放。
- 实时路径仍用 `conversation.delta`（`message_added` / `message_updated` / `message_removed` + index）做原地更新。
- v3 为传输层协议：实时经 WebSocket 下行；历史经 HTTP 按需生成，不落盘。

## 8. 推荐客户端处理流程

1. `listen` 订阅会话；事件按 `sessionId` 分发给各自的会话状态，互不影响。
2. 收到 `session.meta` -> 用首包历史与 `running` 覆盖该会话；更早一页用 `GET /api/sessions/replay?compact=1&before=…`。
3. 收到 `session.ready` -> 允许发送 prompt。
4. 持续消费 `query.progress` / `conversation.delta`；`run.lifecycle` 只更新运行态，不写聊天。
5. 收到 `turn.terminal` -> 结束本 turn，依据 `status` 更新 UI 状态（不把 `resultText` 写入聊天时间线）。
6. 收到 `session.error` -> 标记当前会话/turn 异常。
7. Cursor ACP 基座额外可能下发 `cursor.extension`（扩展 method 透传）与由 `cursor/task` 映射的 `run.lifecycle`；说明见 [cursor-acp.md](cursor-acp.md)。

## 9. 实现锚点（代码位置）

- HTTP compact 回放：`internal/session/module.go` `handleReplay`、`internal/common/store/session_history.go`
- 前端分发与会话状态：`apps/web/src/features/chat/session/chatSessions.ts`、`ChatSession.ts`
- 进程内执行：`internal/agentloop/`（openai/anthropic）
- Cursor ACP 基座：`internal/runner/cursor_acp.go`、`internal/channel/manager.go` `ensureRunner`
- 网关事件分发：`internal/channel/manager.go`

