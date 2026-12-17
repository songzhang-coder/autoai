# 记忆分层：上下文预算统一方案

适用于所有基座。`MEMORY.md` 目前被整份或硬切后注入每轮上下文，两个基座各自失血：AgentLoop 切掉关键章节，Cursor ACP 撑爆窗口。分层放在内核，两个基座共用同一份渲染结果。

## 1. 结论

分层是内核能力（`internal/kernel`），不是某个基座的补丁。两个基座只负责「把渲染结果放到自己的投递位」。

现状实测（同一份 `MEMORY.md`，bot `sample-a`，92,061 字节 / 53,391 字符）：

| 基座 | 注入策略 | 实际注入 | 后果 |
|---|---|---|---|
| AgentLoop（openai/anthropic） | `clipMemory` 按 8KB 字节硬切 | 4,793 字符 | **丢掉 10 个章节**，含「待用户定」「用户偏好」「环境」 |
| Cursor ACP | `pushAccountMemory` 全量 | 52,938 字符 | 占单轮 prompt 的 **91.8%**，17 轮撑满 1M 窗口 |

两者是同一个病的两面：**没有按「每轮是否需要」来分层**。

三条改动，全部落在内核层：

| 优先级 | 改动 | AgentLoop 收益 | Cursor ACP 收益 |
|---|---|---|---|
| P0 | 内核分层渲染：L1 常驻 + L2 台账 + L3 索引 | 4,793 → 约 17,000 字符（**恢复被切断的章节**） | 52,938 → 约 17,000 字符（−68%） |
| P1 | L3 归档按需 Read（两基座都有 Read） | 关键章节与归档同时可见 | 归档不再占窗口 |
| P2 | 稳定段迁基座原生机制 | system prompt 天然稳定段，无需额外动作 | L1 进 `.cursor/rules/`，每轮只留 L2 + 索引 |

## 2. 现状证据

### 2.1 AgentLoop：8KB 硬切，静默丢章节

```14:17:apps/server/internal/agentloop/memory.go
const (
	memoryMaxLines = 200
	memoryMaxBytes = 8 * 1024
)
```

`clipMemory` 按字节截断后取最后一个换行：

```70:91:apps/server/internal/agentloop/memory.go
func clipMemory(text string) (string, bool) {
```

用这个 bot 的真实 `MEMORY.md` 复刻该函数，结果：

| 项 | 值 |
|---|---|
| 原文字符 | 53,391 |
| 截断后 | 4,793 |
| 保留的章节 | `## Index`、`## 项目 现状`、`## 项目 用户决定的原话`（后半段被切） |
| **被丢掉的章节** | `项目 进行中/待办`、`待用户定`、`已完成近况`、`IM`、`每日早报`、`OKR`、`周报`、`用户偏好`、`工单`、`环境` |

被丢掉的是**决策与执行直接依赖的内容**：待办、待用户定、用户偏好、环境（测试机地址与账号）。保留的反而是归档流水（决定原话）。

跨 bot 统计（`wc -c`）：

| bot | MEMORY.md 字节 | 是否触发截断 |
|---|---|---|
| 示例甲 `sample-a` | 92,061 | 是，丢 10 章 |
| 示例乙 `sample-b` | 12,249 | 是，尾部截断 |
| 示例己 `sample-c` | 3,772 | 否 |

已有一半以上的 bot 越线。

### 2.2 Cursor ACP：全量注入，占满窗口

`pushAccountMemory` 直接返回整份文件：

```22:47:apps/server/internal/channel/bot_memory.go
func (m *Manager) pushAccountMemory(ctx context.Context, user, sessionID string) string {
```

实测单条 prompt 57,682 字符的构成：

| 段落 | 字符 | 占比 |
|---|---|---|
| Memory 正文 | 52,938 | **91.8%** |
| bot 基线 | 2,909 | 5.0% |
| Session environment | 1,108 | 1.9% |
| Working environments | 439 | 0.8% |
| 用户真实提问 | 137 | 0.2% |

窗口 1,000,000（Cursor `token_details` 实测），每轮约 43k token，**19 轮即满仓**。该会话已自动压缩 16 次，阈值 90.2%–96.4%。

### 2.3 记忆内部：归档占大头

| 章节 | 字符 | 性质 |
|---|---|---|
| 项目 用户决定（原话） | 17,572 | L3 归档 |
| 每日早报历史 | 17,578 | L3 归档 |
| 项目 进行中 / 待办 | 4,955 | L2 台账 |
| 待用户定 | 4,577 | L2 台账 |
| 用户偏好 | 3,243 | L1 常驻 |
| IM | 1,206 | L1 常驻 |
| 项目 现状 / 已完成近况 | 1,564 | L1 / L2 |
| 环境 / Index / 其余 | 2,696 | L1 常驻 |
| **合计** | **53,391** | |

两个归档章占 66%。它们回答「过去发生过什么」，日常决策靠的是偏好、环境、现状、待办。

## 3. 内核层设计

分层实现在 `apps/server/internal/kernel/memory_layers.go`，与基座无关：

```go
// 章节与层级
type MemorySectionDoc struct{ Title, Body string }
type MemoryTier int  // TierAlways / TierWorking / TierArchive

func SplitMemory(body string) []MemorySectionDoc
func MemoryTierOf(doc MemorySectionDoc) MemoryTier
func RenderMemory(docs []MemorySectionDoc, tierOf func(MemorySectionDoc) MemoryTier) (body string, demoted bool)
func MemoryFingerprint(docs []MemorySectionDoc) string
```

`demoted` 表示有章节只给了索引：注入的不是全文，写回前需自行 Read。基座据此决定 read-cache 的 `Partial`。

层归属按标题关键词判定，未知标题归**常驻**（宁可多注入，不让内容消失）：

| 层 | 关键词 | 含义 |
|---|---|---|
| L1 常驻 | 无匹配（默认） | 每轮决策都要用 |
| L2 台账 | `待办`、`进行中`、`待用户定`、`已完成` | 每轮工作流要读 |
| L3 归档 | `原话`、`早报`、`周报`、`历史` | 按需 Read |

注入正文超出 `MemoryRenderLimit`（64,000 字符）时降级：先把 L2 也转索引，仍超再截断并写明「其余内容用 Read 读取本文件」。

L3 输出形如：

```text
## 归档（按需读取）
以下章节不逐轮注入：需要时用 Read 打开上面 Path 指向的文件，按章节标题定位。
- 项目 用户 10-27 16:29 的决定（原话）· 17572 字符
- 每日早报（用户 10-29 08:19 …）· 17578 字符
```

路径已由 `MemorySection` 常驻（`prompt_sections.go`），模型据此可直接 Read：注入的 Path 为绑定终端 `WorkspaceRoot` 下的 `.autoai/bots/{botId}/MEMORY.md`；AgentLoop 的 `resolveReadPath` 把 `.autoai/bots/...` 钉在工作区根，不拼进 bot CWD。

## 4. 各基座投递

分层结果只有一份，投递位置按基座原生机制决定。

### 4.1 AgentLoop（已落地）

```37:53:apps/server/internal/agentloop/memory.go
	raw, info, err := desk.Read(ctx, rel)
	if err != nil || info.IsDir {
		return MemoryDoc{Path: path}
	}
	body, partial := kernel.RenderMemory(kernel.SplitMemory(string(raw)), kernel.MemoryTierOf)
	return MemoryDoc{Path: path, Content: body, Partial: partial, Mtime: info.ModTime}
```

投递位是系统提示词的 `# Memory` 段。系统提示词本身是稳定前缀，`runtime_config.go` 里缓存到 `rc.systemPrompt`，同一会话内不逐轮重算，因此这部分对 API 是稳定缓存前缀，成本低于 Cursor 的逐轮 user 前缀。

`clipMemory` 与 `memoryMaxBytes`/`memoryMaxLines` 已删除。`demoted` 直接映射为 read-cache 的 `Partial`：归档未被注入时，Edit/Write 要求先整读，避免模型凭索引猜内容。

### 4.2 Cursor ACP（P0 + P1 已落地）

`pushAccountMemory` 逐轮只投 L2 + L3 索引（`RenderMemoryCursorPrompt`）；L1 在启动时写入 `.cursor/rules/autoai-memory-{botId}.mdc`。

| 文件 | 改动 |
|---|---|
| `channel/cursor_rules.go` | 把 L1 段写成 `.cursor/rules/autoai-memory-{botId}.mdc` |
| `channel/backend_cursor.go` | 启动阶段紧邻 `SyncCursorSkills` 调用 rules 同步 |
| `runner/cursor_acp.go` | `rulesFingerprint`（`kernel.MemoryAlwaysFingerprint`）并入「变化则跳过 resume 走 session/new」 |

投递位分两处：

- **L1 → `.cursor/rules/autoai-memory-{botId}.mdc`**：会话建立时快照进规则上下文，不占逐轮 prompt；按助手隔离避免同仓 CWD 互相覆盖。
- **L2 + L3 索引 → 逐轮 prompt 前缀**：台账随工作推进变化，必须每轮可见。

规则机制的四点约束已在本机 Cursor CLI `2026.10.01-e373342` 实测：

| 实测项 | 结果 |
|---|---|
| 模型能否直接用规则内容（不调用工具） | 能。建会话后直接问口令，原文答出，无 tool_call |
| 62,782 字符规则文件是否截断 | 不截断，文件末尾内容也能答出 |
| 会话内改规则文件 | 不生效，仍用旧值 |
| 重启进程后 `session/load` | **不重读**，仍用旧值 |

第四点决定必须做指纹判定：规则只在 `session/new` 时快照，内容变化要主动 `session/new`。

共享 cwd 约束：同工作区多 bot 时 `alwaysApply` 规则对所有会话可见。因此 rules 只放**同工作区一致的内容**（L1 中的偏好、环境这类），岗位专属台账留在 L2 逐轮注入；规则文件名按 `autoai-memory-{botId}.mdc` 隔离。

## 5. 收益

真实样本的实测结果（`MEMORY.md` 53,786 字符）：分层后 **17,866 字符，为原文的 33%**，且「待用户定」「用户偏好」「环境」等台账与常驻章节全部保留。

上线实测（同一 bot 会话，连续两次真实投递）：

| 项 | 改造前（10:26） | 改造后（10:34） |
|---|---|---|
| 单条 prompt | 58,580 字符 | **22,725 字符（−61%）** |
| 其中 Memory 段 | 52,938 字符 | **18,269 字符** |
| 其中 bot 基线 | 2,909 | 2,909 |
| 其中环境与会话选择 | 1,318 | 1,396 |
| 归档章节 | 全文内联 | 只出 3 行索引 |

| 阶段 | AgentLoop 注入 | Cursor 单轮 prompt | Cursor 压缩间隔（1M） |
|---|---|---|---|
| 改造前 | 4,793 字符（丢 10 章） | 57,682 字符 | 19 轮 |
| P0（已落地） | 17,866 字符（章节完整） | 22,725 字符 | 55 轮 |
| P0+P1 | 同 P0，归档可 Read | 约 3,100 字符 | 600 轮以上 |

AgentLoop 的注入量上升（4,793 → 17,866），这是**修正丢章节的代价**，换来决策依据完整。Cursor 侧是纯下降。

按会话现有 647 轮、每轮 43k token 计，P0+P1 累计少推送约 880 万 token，压缩次数从 16 次降到 1–2 次。

## 6. 验收

已由单测覆盖（`internal/kernel/memory_layers_test.go`、`internal/agentloop/prompt_test.go`）：

1. **章节完整性**：`TestCollectBotMemoryKeepsWorkingSections` 断言台账与常驻正文都在，归档正文不出现。
2. **分项渲染**：`TestRenderMemoryKeepsWorkingDropsArchive` 断言 L1/L2 全文、L3 只出索引。
3. **超预算降级**：`TestRenderMemoryOverBudgetDemotesWorking` 断言超 64k 时台账转索引且常驻段存活。
4. **切分与层级**：`TestSplitMemoryKeepsPreambleAndSections`、`TestMemoryTierOfClassifies`。
5. **指纹**：`TestMemoryFingerprintTracksContent` 断言内容变化即变指纹。

上线后现场验收：

1. **体量（Cursor）**：真实 bot 会话里单条 prompt 字符数 < 25,000；P1 完成后 < 3,500。
2. **归档可达（两基座）**：让模型「回顾 10 月 27 日用户对 项目 的原话」，通过 Read `MEMORY.md` 给出内容，不依赖注入。
3. **决策一致**：改造前后各问一次「用户偏好里对回复风格的要求」「项目 测试机是哪台」，答案一致。

## 7. 实施清单

| 步骤 | 文件 | 状态 |
|---|---|---|
| 1 | `internal/kernel/memory_layers.go`（新增） | 已完成 |
| 2 | `internal/agentloop/memory.go` 删 `clipMemory`，改调 `RenderMemory` | 已完成 |
| 3 | `internal/agentloop/prompt_test.go` 用分层断言替换 `clipMemory` 测试 | 已完成 |
| 4 | `internal/channel/bot_memory.go` 的 `pushAccountMemory` 改调 `RenderMemory` | 已完成 |
| 5 | `internal/channel/cursor_rules.go`（新增）写 `.cursor/rules/autoai-memory-{botId}.mdc` + 指纹 | 已完成 |
| 6 | `internal/channel/backend_cursor.go` 启动阶段调用 rules 同步 | 已完成 |
| 7 | `internal/runner/cursor_acp.go` `rulesFingerprint` 并入 resume 判定 | 已完成 |

## 8. 风险与对策

- **AgentLoop 注入变多**：4,793 → 17,866 字符是修正缺陷，不是回退。若要压，先降 L2 体量（台账写得更短），而不是切掉章节。
- **L3 需要多一次 Read**：索引行带章节标题与字符数，模型据此判断值不值得读。
- **写回安全**：`demoted` 映射为 read-cache 的 `Partial`，归档未被注入时 Edit/Write 要求先整读，模型无法凭索引猜内容写入。
- **规则快照时机（Cursor）**：会话内改规则不生效，`session/load` 也不重读。对策是第 7 步指纹判定。
- **共享 cwd（Cursor）**：多 bot 同目录时规则互相可见。对策是 rules 只放公共内容。
- **回退**：`RenderMemory` 的 `tierOf` 传 `func(MemorySectionDoc) MemoryTier { return TierAlways }` 即恢复整份注入。
