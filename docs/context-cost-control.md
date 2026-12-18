# 上下文成本控制：轮换方案

解决「每轮工具调用都重读整段上下文」导致的成本放大。核心手段是在**回合边界换新 ACP 会话**，让上下文回到起点，而不是等 Cursor 自己在 91% 时才压。

## 1. 成本模型

Cursor 侧按「每次请求的完整上下文」计费：

```text
单个回合成本 = 该回合工具调用次数 × 当回合上下文大小
```

实测印证（10-30 与 11-02 数据）：

| 会话 | 工具调用 | 上下文 | 单轮成本 |
|---|---|---|---|
| `sample-a`（L3、98 次调用） | 98 | 657k | 5,287 万 |
| `sample-b`（巡检 bot、34 次调用） | 34 | 744k | 2,777 万 |
| `sample-c`（巡检 bot、7.3 次/轮） | 219 | 253k | 8192 万/天 |

**上下文越大、调用越多，成本是两者的乘积。**压缩只改变上下文，不改变调用次数；轮换两者都不改，但把上下文拉回原点。

## 2. 实测增长速率

从 Cursor `ConversationState.token_details` 还原（`mode=ro` 读 WAL，`immutable=1` 会漏最新状态）：

| 会话 | 类型 | 回合数 | 每回合增长（中位） | 峰值 | 压缩 |
|---|---|---|---|---|---|
| `sample-b` | 巡检 bot | 134 | **6,466** | 900,917（91%） | 1 次，回落到 32,140 |
| `sample-d` | 开发 worker | 5 | **22,282** | 282,181 | 0 次 |

两个关键事实：

1. **bot 每回合只涨 6.5k，但要跑 134 回合才撞到 91%**。它靠着长寿命把成本摊成锯齿。
2. **worker 每回合涨 22k**，5 回合就到 28 万。它的成本集中在单回合内的几十次工具调用。

推论：轮换对 bot 收益最大，对 worker 只能兜住极端情况。

## 3. 轮换阈值

上下文沿 `C(t) = C0 + G×t` 线性增长（`C0` 为分层后的前缀，约 20k）。按上限 `X` 轮换时平均上下文为 `(C0 + X)/2`。

现状（无轮换，靠 Cursor 在 910k 压缩）：平均 ≈ 465k。

| 上限 X | bot 轮换间隔 | 平均上下文 | 相对现状 |
|---|---|---|---|
| 100k | 12 回合 | 60k | **7.8 倍** |
| **150k** | **20 回合** | **85k** | **5.5 倍** |
| 250k | 35 回合 | 135k | 3.4 倍 |
| 400k | 58 回合 | 210k | 2.2 倍 |

**取 150k 作为 bot 主会话阈值**：距 Cursor 自己的 910k 有 6 倍余量，巡检 bot 每天约 2 次轮换（43 回合/天 ÷ 20）。

worker 会话取 400k：单个任务通常 5 回合内结束，阈值只是兜底，避免误伤长任务。

## 4. 会不会影响 bot 交互

按「只换 Cursor 侧上下文、不动 autobot 会话」设计：

| 项 | 是否受影响 | 说明 |
|---|---|---|
| Web 对话历史 | 不受影响 | autobot 会话不变，事件照常落库与回放 |
| 岗位职责（session rules） | 不受影响 | 存在 `session_overrides`，与 Cursor 会话无关 |
| `MEMORY.md` | 不受影响 | bot 级文件，换会话照常注入 |
| cwd / 工作区绑定 | 不受影响 | 由 `WS_WORKSPACE_DEVICE` 决定 |
| 最近几轮的对话内容 | **会丢** | 这是唯一代价，靠 `MEMORY.md` 与下一轮摘要补偿 |
| 进行中的任务 | 不受影响 | 只在回合边界轮换，绝不打断进行中的回合 |

两条约束把「丢记忆」的影响压到最小：

1. **只在该回合由自动唤醒（beat=wake/scheduled）结束时轮换**。人主动发消息的回合不轮换，用户「刚才那事怎么样了」不会失忆。
2. **worker 会话不轮换**（阈值 400k 仅兜底）。长任务在 worker 里进行，它必须保留任务上下文。

bot 的岗位设计本就依赖 `MEMORY.md` 跨会话续接（`session.duty`、`Memory` 段都在提醒它写下来），轮换正好落在它的设计假设上。

## 5. Cursor ACP 默认机制能改到什么程度

**改不了的**（在 `cursor-agent` 二进制内部，闭源、且无配置入口）：

| 项 | 现状 |
|---|---|
| 压缩触发阈值 | 91%（实测 90.2%–96.4%），写死在 CLI 里 |
| 压缩策略 | 历史折叠成 `<summary>` + 只留最近 16–30 条 + 清空旧工具结果 |
| 上下文窗口 | 1,000,000 |
| 工具结果是否裁剪后入上下文 | CLI 自行决定 |

依据：`cli-config.json` 22 个顶层键（permissions / model / network / sandbox / steering / rewind …）里没有任何 context、compaction、token 相关项；二进制里 `CURSOR_` 前缀环境变量为 0 个。

**能改的**（都在我们自己这层）：

| 能力 | 现成代码 |
|---|---|
| 何时新建 ACP 上下文 | `runner.ClearCursorACPSessionID` + `m.closeRunner` → 下次 `ensureCursorBackend` 走 `session/new` |
| 是否复用旧上下文 | `initializeCursorACP` 的 resume / load / new 三分支 |
| 每轮往 prompt 放什么 | `CursorPromptPrefix` + 记忆分层（已落地） |

已实测的两条硬约束，决定了只能用 `session/new` 做重置：

| 实测 | 结果 |
|---|---|
| 会话内改 `.cursor/rules` | 不生效 |
| 重启后 `session/load` | **也不重读**，仍用旧值 |
| `session/new` | 唯一干净的上下文重置点 |

所以本方案不依赖修改 Cursor，只控制它的**会话生命周期**。

## 6. 实现

### 6.1 代码硬约束（主要手段）

本节是方案设计时的草案。仓库中没有 `acp_rotate.go`，也没有 `maybeRotateCursorContext`。
实际落地的是压缩而不是直接丢弃旧上下文：`apps/server/internal/channel/acp_compact.go` 的 `CompressSessionContext`
在 wake 结束后按 `kernel.BotCompactTokens`（150k）触发，对 Cursor ACP 会话先生成摘要，再 `ClearCursorACPSessionID`、
`closeRunner`、`resetACPContextUsage`，并发出 `context.rotated` 事件。下面的代码是草案，不是当前实现。

```go
const (
    // 主会话（bot）上下文上限：约 20 个巡检回合轮换一次。
    acpRotateBotTokens = 150_000
    // 长任务 worker 上限：仅兜住极端情况，正常任务不会触发。
    acpRotateWorkerTokens = 400_000
)

// maybeRotateCursorContext 在回合结束时按上限换新 ACP 会话。
// byBeat 为真表示本回合由自动唤醒触发，此时换会话不会打断人与人之间的对话。
func (m *Manager) maybeRotateCursorContext(sessionID, userID string, byBeat bool) {
    if !byBeat {
        return
    }
    limit := acpRotateWorkerTokens
    if m.isBotMainSession(sessionID) {
        limit = acpRotateBotTokens
    }
    if m.acpContextUsed(sessionID) < limit {
        return
    }
    // 1. 清映射 → 下次 ensure 走 session/new
    runner.ClearCursorACPSessionID(m.config.AgentsRoot, sessionID)
    // 2. 关进程，释放旧上下文
    m.closeRunner(sessionID, "context_rotate")
    // 3. 本地占用回到前缀量级
    m.resetACPContextUsage(sessionID)
    // 4. 落一条可见事件，便于对账
    m.pushContextRotated(sessionID, userID, used)
}
```

挂载点：`backend.go` 的 `RunPrompt` 末尾，`finalizeCursorACPPrompt` 之后。

```go
m.finalizeCursorACPPrompt(sessionID, run.UserID, err)
m.maybeRotateCursorContext(sessionID, run.UserID, strings.TrimSpace(run.Job.Beat) != "")
```

配套三个小函数：

| 函数 | 位置 | 说明 |
|---|---|---|
| `isBotMainSession` | `bots` store 已有 `GetBotBySession` | 会话是否是该 bot 的主会话 |
| `acpContextUsed` | `acp_usage.go` 已有 `contextUsedTokens` | 直接读 |
| `resetACPContextUsage` | `acp_usage.go` | 占用与 `settledTokens` 一起归零 |

### 6.2 交接：轮换后不丢关键状态

轮换后新会话没有历史。已有机制覆盖绝大部分：

| 状态 | 来源 | 是否需要额外动作 |
|---|---|---|
| 岗位职责 | `PROMPT_SESSION_RULES`，每轮注入 | 否 |
| 记忆（待办、偏好、环境） | `MEMORY.md`，每轮注入 | 否 |
| 环境与工作区 | `Session environment` 段 | 否 |
| 「上一段对话发生了什么」 | 无 | **需要一行提示** |

在 `CursorPromptPrefix` 的输出末尾补一句（仅轮换后的第一轮）：

```text
（本轮起用新的上下文；此前进展见 Memory 与最近一次 Emit session.sleep 的 text。）
```

实现上用一个 session 级标记 `rotatedAt`，`beginACPPrompt` 读到标记时注入、注入后清除。

### 6.3 单回合满 50 → compact 续跑（已落地）

一次用户 prompt 内每次模型回复计 1 轮，满 **50** 先 **compact 再同任务续跑**，不设压缩次数上限。不写提示词软约束。

| 会话 | 150k 上下文轮换 | 满 50 compact 续跑 |
|---|---|---|
| Bot 本尊 | 有（§6.1） | 有 |
| 普通会话 | 无 | 有 |
| 长任务 worker | 无 | 有 |

实现：

- 常量 `kernel.MaxPromptTurns = 50`
- AgentLoop：`runLoop` 满 50 调用 `ForceCompact`，轮次清零继续；压缩失败才终态 `failed` / `reason=max_turns`
- Cursor ACP：第 51 波起 `compact_continue`（压缩 + 自动入队续跑，不向本尊报「长任务结束」）
- UI：压缩失败时 `sessionErrorText` 显示「已达最大工具轮次，未给出最终结论」

## 7. 预期收益

按一次用量样本推算比例（不是某个账户的账单）：

| 会话类型 | 今日 token | 占比 | 轮换后 | 降幅 |
|---|---|---|---|---|
| 巡检 bot（`sample-e` 253k、`sample-b` ~800k） | 1.37 亿 | 74% | ~2,500 万 | **−82%** |
| 长任务 worker（4 个） | 4,180 万 | 22% | ~3,500 万 | −16%（仅极端情况触发） |
| 人工查 bug | 590 万 | 3% | 不变 | — |
| **合计** | **1.86 亿** | | **~6,600 万** | **−65%** |

轮换把巡检会话的上下文拉回起点，样本里约占四分之三的 token 会一起降下来。

## 8. 验收

1. **轮换真实发生**：连续跑 25 个巡检回合，DB 里出现 `context.rotated` 事件，前后 `cursor-sessions/<id>.json` 的 `acpSessionId` 变化。
2. **上下文回落**：轮换后下一轮 `contextUsage.totalTokens` 归零（真压 `resetACPContextUsage`），随后随新回合增量再涨；圆环 `rawMaxTokens` 为 150k。
3. **单轮成本下降**：同一 bot 连续 10 个回合的 Cursor 计费事件总额，相比改造前同等工作量下降 3 倍以上。
4. **人机对话不断线**：人发消息触发的回合不轮换（`byBeat=false`），轮换前后 `acpSessionId` 不变。
5. **本尊 150k 仍在**：bot 主会话 wake 结束占用到阈值会 compact/换会话；普通会话与 worker 不走 150k。
6. **满 50 compact 续跑**：单回合连续工具波推到 50 后压缩并继续；长任务中途续跑不向本尊报「结束」。
7. **记忆不丢**：轮换后问「项目的测试机是哪台」「用户偏好对回复风格的要求」，答案与轮换前一致（答案在 `MEMORY.md`）。

## 9. 风险与对策

| 风险 | 对策 |
|---|---|
| 轮换丢最近对话 | 只在自动唤醒回合轮换；`MEMORY.md` + `sleep` text 兜底 |
| 轮换过于频繁导致频繁起进程 | 150k 阈值下 bot 约 20 回合一次，与进程重启成本相比仍划算 |
| 轮换时 Cursor 进程未彻底退出 | `closeRunner` 已按 `AUTOAI_ACP_SESSION` 标记清扫残留 |
| 阈值对小任务过严 | worker 阈值 400k，且只在回合结束判定 |
| 回退 | 把上限设为 0 或加开关 `ACP_CONTEXT_ROTATE=off` 即恢复当前行为 |
