# Context 与 Harness

一次模型调用由三部分组成：`System` + `Messages` + `Tools`。  
**Harness** 是包住模型的运行时：组装 Context、驱动 agent loop、执行 Tools、持久化与 cold start。  
机制级验收清单见 [agentloop-mechanisms.md](./agentloop-mechanisms.md)。

Composer 旁的 **Context Usage** 圆环打开后进入 **Context** 页签，分项与下文 **§3** 一一对应：占比条 / 图例 / 点击展开正文同源。

---

## 1. Harness

```
UI
  ↓
channel          入站启动 prompt、progress、permission、事件落库
  ↓
kernel.RuntimeSpec   Env / Skills / MCP / Model
  ↓
agentloop.Session    组装 System、Messages projection、调模型、orchestrate Tools、compact
  ↓
LLM  ←→  Tools（内置 + MCP） / Desktop
  ↓
store            conversation.delta + context.checkpoint
```

| 角色 | 本仓库 | 职责 |
|---|---|---|
| Model | `llm.Streamer` | 推理；产出文本或 `tool_use` |
| Harness | `channel` + `kernel` + `agentloop` + `store` | 组装 Context、gate 与执行 Tools、管理状态与恢复 |
| Tools | 内置 + 插件 MCP + Host | 文件、Shell、浏览器、Skill、远控等 |
| Environment | Desktop / `autoai-runtime` | 工作区与执行面 |

Agent loop（`RunTurn` → `runLoop`）：

```
刷新 System 与 Tools schema
追加用户消息（Skill、Steer）
while 未结束:
  按需 compact
  调用模型（System + Messages projection + Tools）
  若有 tool_use → orchestrate → 写回 tool_result
  否则收尾
```

相关能力：`permission.request`、Cancel / AbortHard、max_tokens resume、prompt-too-long 时强制 compact 再试、Steer 注入下一轮、progress（附带 `contextUsage` 汇总）。

---

## 2. Context 三层 ↔ Usage 分项

发给模型的 Context 与 UI 分项对齐如下：

| 层 | Usage 分项（§3） | 存放 | 重建时机 |
|---|---|---|---|
| System | System prompt / Rules / Environment / Skills / Tool definitions | `runtimeConfig.systemPrompt`（分段拼接） | Open / ApplyRuntimeSnapshot / MCP 就绪 |
| Messages | Conversation | `Session.messages` → projection | 每轮追加；`/clear`、compact 改写 |
| Tools schema | （计入 Tool definitions 的 schema 侧；System 内另有 Tools 索引正文） | `runtimeConfig` → `llmTools()` | 与 System 同步 |

UI 回放全部 `conversation.delta`；模型侧使用 checkpoint 截断后的 Context。  
`RuntimeSpec` 是 Harness 的运行时输入：Env、Skills、MCP、Model（凭据仅在 Model）。  
`PROMPT_*` 写入 SessionEnv，供分段覆盖/追加；`SessionContext` 的 `KEY=value` 行只含会话上下文字段。

---

## 3. Context Usage 分项（与 UI 对齐）

数据源：`sessions.context_usage`（每轮模型 API 回报后写入的会话状态）；`GET /api/sessions/context?sessionId=` 只读该列并刷新当前窗上限。  
写入：`agentloop.addUsage` 按当次真实 System 分段 + Messages + Tools schema 粗估分项，对齐 API `input_tokens` 后投影落库；ACP 写 Conversation 单桶。

| 顺序 | `id` | UI 名称 | 正文来源（点击展开） | 组装口径 |
|---|---|---|---|---|
| 1 | `baseline` | System prompt | System 段 `baseline` | `PROMPT_BASELINE` 整段替换；缺省为内置 `defaultSystemPrompt`（`system_prompt.go`） |

| 2 | `tools` | Tool definitions | System 段 `tools` | 启用工具首句索引 + `PROMPT_TOOLS_NOTE`；完整参数以 Tools schema 为准 |
| 3 | `session_rules` | Rules | System 段 `session_rules` | `PROMPT_SESSION_RULES` + `RuntimeSpec.SessionContext()`（CWD / 插件选择等） |
| 4 | `skills` | Skills | System 段 `skills` | 技能名称 + 短描述索引 + `PROMPT_SKILLS_NOTE`；全文由 Skill 工具加载 |
| 5 | `environment` | Environment | System 段 `environment` | cwd / date / git / 工作区 `AGENTS.md` + `# Working environments`（绑定机、终端 id/label 稳定列表、`deviceId` 用法；不含 online/caps）+ `PROMPT_ENVIRONMENT`；Cursor 前缀同样附带该段 |
| 6 | `memory` | Memory | System 段 `memory` | `## Notes` 为助手级 `AUTOAI_MEMORY`（工作区根下 `.autoai/bots/{botId}/MEMORY.md`，注入为 `WorkspaceRoot` 绝对路径；L1/L2 全文、L3 标题索引）。换工作空间仍是同一份 |
| 7 | `conversation` | Conversation | Messages 摘要（条数 + 近期 role 列表） | checkpoint 之后的模型侧 Messages；投影前 JSON 体积参与 token 估算 |

### 组装顺序（拼进 `systemPrompt`）

与 `kernel.ApplyPromptSections` / `inspectSystemSections` 一致：

```
[baseline]                 # System prompt
# Session rules            # Rules（有内容才有段）
# Environment              # Environment
# Memory                   # Notes（有 MEMORY 路径才有段）
Available skills …         # Skills
Tools: …                   # Tool definitions（System 内索引）
```

注入的 `AGENTS.md`、`MEMORY.md` 记入已读缓存；Notes / AGENTS 用 Edit。

### Tokens 与占比

| 字段 | 含义 |
|---|---|
| 分项粗估 | `ceil(utf8字符数 / 4)`；Conversation 对每条 message JSON 求和 |
| `totalTokens` / `percentage` | 优先用回合里 API 回报的占用；有 API total 时把各分项按粗估比例缩放到该 total |
| `rawMaxTokens` | 上下文窗口上限（Loop 缺省随模型；Cursor ACP 为本尊压缩门闩 150000） |
| 图例占比 | `分项 tokens / rawMaxTokens`（与堆叠条同口径） |

Cursor ACP 多数版本不上报真实 usage：占用按本回合文本增量估算，回落只在产品真压（wake ≥150k / `/compact` → `resetACPContextUsage`）；`sessionUsage` 仍记会话累计流入量，两者互不冒充。详见 [`context-cost-control.md`](context-cost-control.md)。

进度事件里的 `contextUsage` 为汇总；点开圆环后拉 `/api/sessions/context` 补齐 `categories` 与各段 `body`。

### UI 验收

1. Composer meta：圆环显示总占用百分比。  
2. 点击圆环：打开 **Context** 插件页签（标题、`% Full`、`~tokens / max`、堆叠条、图例）。  
3. 图例每行：色块 + 名称 + `tokens · 占比`。  
4. 点击色条或图例行：展开该分项正文（System 段全文；Conversation 为近期消息 role / index / 正文预览）；再点收起。

---

## 4. Messages（Conversation）

- **写入**：user / Skill（`isMeta`）/ assistant / `tool_use` / `tool_result`；错误为 `Type=system`（UI 可见，projection 丢弃）
- **Projection**：`toLLMMessages` → tool_result budget（>50k）→ 去掉 system → `coalesceToolRounds`（合并 assistant、补齐 / 丢弃孤儿 `tool_result`）

---

## 5. Compact

每次模型调用前执行 `applyCompactCycle`；`/compact` 为强制。

1. **Threshold**：context window（llm 服务商 `contextWindow`，未写回退 1M）− 输出预留 − 13k  
2. **Microcompact**：旧的长 tool_result 替换为占位  
3. **摘要 compact**：边界 system + summary + 恢复近期已读文件与已调用 Skill  
4. 成功或 `/clear` → 写出 `context.checkpoint`
