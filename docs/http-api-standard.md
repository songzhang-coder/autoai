# HTTP API 标准

本文档定义 Go 网关 REST、NDJSON 流与 WebSocket 错误的统一响应格式。

## REST JSON

### 成功

| 场景 | 形状 | HTTP 状态 |
|------|------|-----------|
| 单对象 | `{ "ok": true, "data": T }` | 200 |
| 创建 | `{ "ok": true, "data": T }` | 201 |
| 列表 | `{ "ok": true, "data": [...], "total"?, "page"?, "pageSize"? }` | 200 |
| 无体 | `{ "ok": true }` | 200 |

实现：`internal/common/httpx/response.go` 中的 `Success`、`Created`、`List`、`NoContent`。

### 失败

```json
{ "error": true, "message": "..." }
```

配合 4xx/5xx HTTP 状态码。实现：`httpx.Error`。

### 例外

以下端点不套信封，保持原始响应：

- 文件/zip 下载（`ServeFile`、runtime export）
- 插件 fetch 透传（`plugin.fetch` 上游 body 原样转发）

## NDJSON 流

每行一个 JSON 对象：

```json
{ "event": "progress", "data": { "line": "..." } }
{ "event": "done", "ok": true, "data": { "branches": [], "current": "main", "repoReady": true } }
{ "event": "error", "error": true, "message": "..." }
```

实现：`httpx.NDJSONProgress`、`NDJSONDone`、`NDJSONError`。

## WebSocket v3

事件流保持 v3 信封（见 `docs/ws-v3-protocol.md`），不在顶层套 `{ ok, data }`。

`session.error` 的 `data` 字段统一为：

```json
{ "error": true, "message": "..." }
```

## Terminal WebSocket

- HTTP 鉴权失败：REST 错误格式（`httpx.Error`）
- 运行时错误：`{ "type": "error", "error": true, "message": "..." }`

## 字段去重原则

- 列表不再返回 `items` 与领域键（如 `agents`/`tasks`）的重复别名
- 实体不再返回同义字段（如 `id`/`agent`、`cwd`/`operWorkspaceDir`、`current`/`branch`）
- 配置字段仅从 `config` 读取，不在顶层重复（如 `whentouse`、`mcpServers`）
