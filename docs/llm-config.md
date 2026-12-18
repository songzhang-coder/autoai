# 模型服务商配置（LLM Config）

版本：v0.1.2+（后端 API 已落地；Web 设置页可用这些接口实现）。适用于 `agent.llm_providers` 表与 `/api/llm/*` 路由。

## 数据与优先级

- 表：`agent.llm_providers`（迁移 `065_llm_providers.sql`）。字段：`id`、`name`、`protocol`、`base_url`、`model`、`api_key`、`auth_token`、`is_default`、`created_at`、`updated_at`。
- `is_default` 由部分唯一索引保证至多一个默认；`POST /default` 在事务内先清旧默认再设置新默认。
- 默认模型解析优先级（每次解析现查，切换默认无需重启网关）：
  1. 会话级 `LLM_*`（插件 `session.model` 写入的会话存储，保持既有逻辑）；
  2. 数据库 `is_default=true` 的服务商；
  3. 网关环境变量 `LLM_*`（回落）。
- 未配置任何默认模型时，助手首轮会提示到设置页配置，或设置环境变量 `LLM_*`。
- `GET /api/llm/status` 返回 `source: "db" | "env" | "none"`，供 Onboarding 判断；环境变量来源时只返回 `hasApiKey`/`hasAuthToken`，绝不返回 Key 明文。

## API（均需 Web 登录，未登录 401）

响应遵循 `docs/http-api-standard.md`：`{ "ok": true, "data": ... }`；错误为 `{ "error": true, "message": "..." }`（连通性测试 `/test` 例外，直接返回探测结果对象）。

| 方法与路径 | 说明 |
|---|---|
| `GET /api/llm/providers` | 列表。字段：`id`、`name`、`protocol`、`baseUrl`、`model`、`isDefault`、`hasApiKey`、`hasAuthToken`、`createdAt`、`updatedAt`；**不返回 apiKey/authToken**。 |
| `GET /api/llm/providers/{id}` | 单个服务商（同上公开字段）。 |
| `POST /api/llm/providers` | 新建。必填：`name`、`protocol`、`model`；非 `cursor` 还需要 `baseUrl`。可选 `apiKey`、`authToken`。返回 201。 |
| `PUT /api/llm/providers/{id}` | 更新。字段可省略表示保持不变；`apiKey`/`authToken` 传空字符串也保留旧值，显式 `clearApiKey: true` / `clearAuthToken: true` 才清空。默认服务商更新后仍须有凭据（非 cursor）。 |
| `DELETE /api/llm/providers/{id}` | 删除。默认服务商拒绝删除（`400`），需先把其它服务商设为默认。 |
| `POST /api/llm/providers/{id}/default` | 设为默认；事务内取消旧默认。非 cursor 必须已配置 `apiKey` 或 `authToken`。 |
| `POST /api/llm/providers/{id}/test` | 连通性测试（约 8s 超时）：OpenAI 兼容 `GET {baseUrl}/v1/models`（`Authorization: Bearer <key>`）；Anthropic `GET {baseUrl}/v1/models`（`x-api-key` + `anthropic-version: 2023-06-01`）；`cursor` / realtime 返回明确的「暂不支持自动探测」说明。直接返回 `{ok,status,latencyMs,message}`（不套 `ok/data` 信封，便于直接判断探测结果），错误信息已脱敏并截断。 |
| `GET /api/llm/status` | `{configured, source, provider{...公开字段}, count}`；不返回 Key。 |

## 示例

```bash
# 创建（不设为默认）
curl -sS -X POST http://127.0.0.1:8765/api/llm/providers \
  -H 'Content-Type: application/json' -b "ws_auth=$TOKEN" \
  -d '{"name":"OpenAI","protocol":"openai","baseUrl":"https://api.openai.com/v1","model":"gpt-4o-mini","apiKey":"sk-..."}'

# 设为默认（之后发消息立即使用，无需重启网关）
curl -sS -X POST http://127.0.0.1:8765/api/llm/providers/<id>/default -b "ws_auth=$TOKEN"

# 连通性测试
curl -sS -X POST http://127.0.0.1:8765/api/llm/providers/<id>/test -b "ws_auth=$TOKEN"
```

## Web 设置页

登录后打开任意助手的「助手设置」→「模型」页签：

1. 顶部状态卡显示当前生效来源（数据库默认 / 环境变量 `LLM_*` / 未配置）；数据库默认修改后立即生效，无需重启网关。
2. 列表展示名称、协议、模型、Base URL、默认标记与密钥状态（仅「已保存/未设置」，不显示 Key）。
3. 「添加服务商」/「编辑」表单支持 name、protocol、baseUrl、model、apiKey、authToken；编辑时密钥留空表示保持不变，可勾选「清除已保存的 API Key/Auth Token」。
4. 行内可「设为默认」「测试连通性」（显示 loading、延迟与脱敏 message）、编辑、删除；删除默认项会收到后端提示，需先切换默认。
5. 页面提示「修改后立即生效，无需重启网关」。网络/401/后端校验错误会直接展示后端返回文案。

## 安全边界（重要）

- **密钥只存服务端**：`api_key` / `auth_token` 只用于 kernel → runtime 的模型调用；HTTP 响应、状态接口、列表接口、错误信息和日志均不输出明文，只给 `hasApiKey` / `hasAuthToken`。
- 当前列以明文存储于 PostgreSQL（与现有 `bot_env` 等运行时密钥一致），依赖数据库本身的访问控制与备份安全（信任边界为拥有数据库访问权限的运维者）。
- **未实现静态加密列**：如部署环境要求数据库静态加密，需要后续改动（例如应用层 KMS/信封加密或 PostgreSQL 透明加密）；在此之前请限制 DB 账号与备份访问。
- 连通性测试错误只返回状态码/截断后的消息，并对可能出现的 key/token 文本做 `[redacted]` 替换。
- 建议在对外部署时通过 HTTPS、限制 `/api/llm/*` 的访问来源（平台已按 Web 登录鉴权），并定期轮换 Key。
- 默认服务商删除被拒绝，避免无默认模型导致会话失败；如需清空默认，请先切换默认或直接维护数据库（运维操作）。
