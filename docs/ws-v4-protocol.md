# WS v4 协议

硬切协议：服务端与客户端只认 `protocolVersion: 4`。v3（`conversation.delta` / `session.meta` / `query.progress` 等）废弃。

对齐 Codex item 生命周期：**delta 只直播，completed 才落库与回放**。

## 1. 信封

```json
{
  "protocolVersion": 4,
  "eventId": "uuid",
  "sessionId": "uuid",
  "turnId": "uuid-or-init",
  "runId": "main-or-uuid",
  "seq": 1,
  "ts": "2026-04-27T08:00:00.000Z",
  "ownerUserId": "user",
  "kind": "snapshot | delta | terminal",
  "type": "…",
  "data": {},
  "artifacts": {}
}
```

- `kind` 仅 `snapshot` | `delta` | `terminal`（无 `update`）。
- 同 `runId` 内 `seq` 单调递增；客户端按 `eventId` 去重。

## 2. 事件与落库

| type | kind | 落库 | 说明 |
|------|------|------|------|
| `channel.ready` | snapshot | 否 | 连接就绪 |
| `session.snapshot` | snapshot | 否 | 附着首包：`items[]`、env、running、usage |
| `session.ready` | snapshot | 否 | 可 prompt |
| `session.error` | terminal | 是 | 错误 |
| `session.env.changed` | delta | 否 | 底栏字段 |
| `turn.progress` | delta | 否 | phase / toolName |
| `turn.terminal` | terminal | 是 | status / reason / sessionUsage |
| `item.started` | delta | 是 | 开槽：`itemId`、`index`、`itemKind`、可选 `message` |
| `item.delta` | delta | **否** | 直播累计 `text`（或工具部分字段） |
| `item.completed` | delta | 是 | 权威终态完整 `message` |
| `item.removed` | delta | 是 | 撤回 |
| `tool.progress` | delta | 否 | 工具进度条 |
| `permission.request` | terminal | 是 | 权限 |
| `plugin.call` | delta | 是 | 绑定 view 的插件动作阶段（可含 `toolType`） |
| `plugin.call.progress` | delta | 否 | 插件进度 |
| `channel.reply` | delta | 是 | Host `Reply` 对用户开口：`kind` 为 text/image/video/audio/file/form |
| `voice.session.started` | delta | 是 | 会话语音桥接通：`callId`、`protocol`、`providerId`、编解码 |
| `voice.session.ended` | delta | 是 | 语音桥结束：`callId`、`reason` |
| `voice.utterance` | delta | 是 | 转写摘要：`role`、`text`、`final`（PCM 不走本通道） |
| `context.checkpoint` / `context.rotated` | snapshot | 是 | 上下文 |
| `run.lifecycle` | delta | 否 | 运行态 |
| `cursor.extension` | delta | 否 | 透传 |

### 语音媒体面

全双工音频走独立 **`/ws/voice?sessionId=`**（Cookie/Runner 鉴权同 `/ws`）：二进制帧为入站/出站音频；JSON 控制含 `voice.ready`、`voice.barge_in`、`voice.commit`、`voice.close`。上游 STS 由会话 `VOICE_*`（voice 插件 `syncVoice`）决定。

### item.data

- `item.started`：`{ itemId, index, itemKind, message? }`  
  `itemKind`：`assistant` | `user` | `tool_use` | `tool_result` | …
- `item.delta`：`{ itemId, index, text }`（助手正文累计全文）
- `item.completed`：`{ itemId, index, itemKind, message }`
- `item.removed`：`{ index }`

### plugin.call.data

- `{ callId, plugin, action, view, phase, input?, output?, error?, chunk?, toolUseId?, toolType? }`
- `toolType: "file"`：通道可过滤的文件交付类型；通道按附件发出 `output` 中的文件
- 提问用户走 `channel.reply`（`kind: form`），不经 `plugin.call`

### channel.reply.data

- `{ kind, text?, path?, absPath?, name?, title?, mime?, size?, callId?, questions? }`
- `kind`：`text` | `image` | `video` | `audio` | `file` | `form`
- Host 工具 `Reply` 产生；通道 listen 按 kind 发给用户 / 写入 IM
- `type=image|video|audio|file|form` 且带 `text` 时，Host 先推一条 `kind=text`，再推主体（caption 与媒体/表单一同送达）

## 3. 客户端处理

1. `listen` → 等 `session.snapshot` 覆盖会话（`items` 写入终态 buffer）。
2. `item.started` → 开槽；随后 `item.delta` 只更新直播层（不进历史 buffer 权威位）。
3. `item.completed` → 写入终态 buffer，清直播。
4. `turn.terminal` → 回合收口（不写气泡正文）。
5. 回放：`GET /api/sessions/replay?compact=1` → `{ items, hasMore, nextBefore }`。

## 4. 与 v3 对照（已删除）

| v3 | v4 |
|----|-----|
| `session.meta` | `session.snapshot`（`messages`→`items`） |
| `query.progress` | `turn.progress` |
| `conversation.delta` + `message_added` | `item.started` |
| `conversation.delta` + `message_updated`（流式） | `item.delta`（不落库） |
| `conversation.delta` + `message_updated`（收口） | `item.completed` |
| `conversation.delta` + `message_removed` | `item.removed` |
