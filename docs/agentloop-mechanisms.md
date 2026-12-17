# AgentLoop 机制清单与验证口径

重构 `apps/server/internal/agentloop` 前后逐条对照本清单：每条机制写明行为、代码位置、验证方式。
「已有」列出现有测试名；「补」是重构前要先补上的测试，补齐后作为重构的验收基线。

基线命令：

```bash
cd apps/server
go test ./internal/agentloop/... ./internal/channel/... ./internal/common/store/...
go test -race ./internal/agentloop/... ./internal/channel/...
cd ../web && bun test src/features/chat
```

---

## A. 会话生命周期

| 编号 | 机制 | 代码 | 验证 |
|---|---|---|---|
| A1 | 打开会话时 CWD 取值顺序：`OpenOptions.CWD` → 运行时输入 env 的 `CWD` → `OperDir` → 进程当前目录；最终写成工作区相对路径（经 Desktop 解析） | `session.go` `Open` / `setGuestCWD` | 已有 `TestOpenCWDSources` |
| A2 | 打开时依次：投影 env（`desktop.GuestRuntimeEnv`）→ 建 Streamer（测试可注入）→ 探测工作区事实 → 生成系统提示词 → 连接 MCP；MCP 连接失败只记日志，会话照常可用 | `Open` / `applySpec` / `bootMCP` | 已有 `TestOpenProjectsPluginDirEnv`、`TestOpenSurvivesMCPFailure` |
| A3 | 暖会话复用：同一工作空间设备 → `ApplyRuntimeSnapshot`；设备变了 → 关旧会话、归还设备、重开；并发重复打开 → 保留先登记的那份并归还新设备 | `channel/loop_session.go` `ensureLoopSession` | 补：channel 层三种分支 |
| A4 | `ApplyRuntimeSnapshot` 每轮替换 env、提示词、技能、模型、MCP；CWD 重新解析，非法时保留旧值并记日志；旧 MCP 工具全部摘掉后重连 | `session.go` | 已有 `TestApplyRuntimeSnapshotReplacesEnvAndConfig`、`TestApplyRuntimeSnapshotStripsMCPTools` |
| A5 | `Close`：标记关闭、取消当前轮、按 `AUTOAI_SESSION_ID` 杀会话残留进程、关闭 MCP | `Close` / `killSessionProcs` | 已有 `TestCloseAndCancelKillSessionProcs` |
| A6 | `Cancel`：取消当前轮 + 杀残留进程。`AbortHard`：再加拒绝所有挂起权限、清挂起载荷、断开浏览器 CDP | `Cancel` / `AbortHard` | 已有 `TestCloseAndCancelKillSessionProcs`、`TestAbortHardWhilePermissionPending` |
| A7 | 后台入口（无浏览器附着）的轮次结束后关闭会话并归还设备 | `channel` `executeLoopPrompt` / `ShouldCloseRunnerAfterTurn` | 补：channel 层断言 `closeLoop` 被调用 |
| A8 | 轮内 panic 在 `RunTurn` 边界兜住，以 failed / `internal panic` 收尾 | `loop.go` `RunTurn` | 补：工具 panic 已由编排层兜住，这里用 Streamer panic 触发 |

## B. 输入解析（`RunTurn` 开头）

| 编号 | 机制 | 代码 | 验证 |
|---|---|---|---|
| B1 | 每轮开头发 `session.meta` 快照（只带 sessionId），附着完成的 `session.ready` 由通道发 | `RunTurn` | 补：事件序列首条断言 |
| B2 | `/clear`（斜杠或 `<command-name>` XML）：清空上下文与已读缓存，发 idle + resolved「Conversation cleared.」 | `RunTurn` / `command.go` | 已有 `TestRunTurnClear`、`TestRunTurnXMLClear`、`TestCommandNameFromXMLClear` |
| B3 | `/compact [自定义指令]`：强制压缩，失败以 failed / `compact` 收尾；成功后继续调用模型（本轮没有新的用户文本） | `RunTurn` | 补：成功与失败各一例，断言压缩后上下文首条为边界消息 |
| B4 | `/<技能名> 参数`：加载技能 → 依次写入「命令元数据」与「技能正文」两条用户消息 → 记住技能供压缩后恢复；加载失败以 failed / `skill_load` 收尾；未知斜杠命令按普通文本处理；`clear`、`compact` 不当技能 | `resolveSkill` / `slashCommandMetadata` | 已有 `TestRunTurnDebugSlashLoadsSkill`、`TestRunTurnDebugCommandXMLLoadsSkill`、`TestRunTurnMissingSkillFails`、`TestRunTurnUnknownSlashStaysPlainText`、`TestParseCommandSlashAndXML`、`TestResolveSkillIgnoresUnknownAndBuiltins` |
| B6 | 写入新用户消息前，先给上一轮悬空的 tool_use 补错误结果并以 `tool_result` 阶段发出 | `emitUserText` / `persistSealedToolResults` | 补：快照里带悬空 tool_use，断言先出 tool_result delta 再出用户消息 |
| B7 | 会话标题：首条用户消息写入后异步生成，每个会话进程只发起一次，标题已定的会话跳过；模型标题不合格时重试一次，再退回首条提问清洗截断（来源记 fallback） | `title.go` | 已有 `title_test.go` 全部 16 个 |

## C. 主循环

| 编号 | 机制 | 代码 | 验证 |
|---|---|---|---|
| C1 | 主会话不设回合上限，一直跑到模型不再调工具或被取消 | `runLoop` | 已有 `TestRunTurnKeepsGoingUntilModelStops` |
| C2 | 每次调用模型前检查自动压缩 | `runLoop` → `applyCompactCycle` | 见 F 组 |
| C3 | 进度阶段：`calling_model` → `thinking`（400ms 节流、不带正文）→ `streaming`（首段正文）→ `executing_tools`（带首个工具名）/ `compacting` → `idle`；进度事件附带 `contextUsage` | `emitProgress` | 已有 `TestRunTurnThinkingProgressIsThrottled`、`TestEmitProgressIncludesContextUsage`；补：完整阶段序列 |
| C4 | 模型错误映射：取消 → cancelled，并给已发出的 tool_use 补「cancelled」结果；首次上下文过长 → 强制压缩后重试一次；再次过长 → failed / `prompt_too_long`；限流 → failed / `rate_limited`；其余 → failed / `model_error` | `runLoop` | 已有 `TestRunTurnAbortEmitsCancelled`、`TestRunTurnPromptTooLong`、`TestRunTurnPromptTooLongRecovers`；补：`rate_limited`、`model_error` |
| C5 | 输出被 max_tokens 截断且没有工具调用：最多续写 3 次，输出上限提到 64000，追加一条「继续」用户消息 | `runLoop` / `tools.MaxTokensResumeMsg` | 已有 `TestRunTurnMaxTokensResumes` |
| C6 | 收尾：本次回复正文或最近一条 assistant 正文非空 → resolved；都为空 → failed / `empty_output`。channel 再兜一层：resolved 且无正文且本轮没有任何 delta → 改成 failed / `empty_output` | `runLoop` / `channel` `normalizeTurnTerminal` | 已有 `TestRunTurnEmptyOutputFailed`；补：channel 层改写 |
| C7 | failed 收尾：先写一条可见的 system 错误消息（`subtype: error`，会落库），文案按原因映射中文，再发 idle 与 `turn.terminal`。cancelled 收尾：`resultText` 取最近一条 assistant 正文 | `finishFailedTurn` / `failedReasonText` | 已有 `TestFailedReasonText`、`TestFailedTurnEmitsVisibleError` |
| C8 | 用户取消时 `RunTurn` 返回 `context.Canceled`，channel 把它当正常结束；其他错误由 prompt 工人通知「runner 异常退出」 | `RunTurn` / `channel` `runPromptItem` | 补：channel 层两种返回 |
| C9 | 运行中纠正（Codex Enter/steer）：`Steer` 缓冲用户文本；每次 `streamAssistant` 前 `drainSteers` 写成可见用户消息；本轮本将 resolved 若仍有纠正则继续循环。不 `AbortHard`。Cursor ACP：同一进程再写一帧 `session/prompt`，旧帧 cancelled 不收口，立刻回显用户气泡。channel `startPromptItem` 在占门闩之前先 `Steer`（agentloop 与 Cursor）；空闲时立刻开一轮（无 `channel_queue`） | `session.go` `Steer` / `loop.go` `drainSteers` / `runner` `SteerPrompt` / `channel` `startPromptItem` | 已有 `TestRunTurnSteerInjectsBeforeNextModelCall`、`TestSteerInactiveWithoutTurn`、`TestAbortHardClearsSteers`、`TestProcessSteerPromptSupersedesInFlight`、`TestHandleSessionMessageSteersActiveCursorPrompt`、`TestStartPromptItemSteersBusyCursor` |

## D. 流式组装

| 编号 | 机制 | 代码 | 验证 |
|---|---|---|---|
| D1 | 正文首段 `message_added`，后续在同一下标 `message_updated`；正文后接工具调用时正文只新增一次 | `streamAssistant` `flushAssistant` | 已有 `TestRunTurnTextOnly`、`TestRunTurnTextThenToolEmitsAssistantTextOnce` |
| D2 | thinking 在流中累积，流结束时与正文一起写进 assistant 消息（thinking 块在前） | `streamAssistant` | 补：断言最终消息块顺序 |
| D3 | 每个 tool_use 在流结束后作为单独的 assistant 消息发出（阶段 `tool_call`），与正文共享 `roundId` | `streamAssistant` | 已有 `TestRunTurnToolThenText`；补：多工具时的下标与阶段 |
| D4 | 工具参数 JSON 解析失败 → 入参 `{}`；缺 id → 生成 uuid；没有 `tool_start` 的 `tool_delta` 自动开新工具；分片里的空格原样保留 | `streamAssistant` / `llm.rawStringFromAny` | 已有 `TestRawStringFromAnyKeepsSpace`、`TestDispatchChatCompletionsKeepsArgumentSpaces`；补：坏 JSON 与缺 id |
| D5 | 用量取最后一次非零值；停止原因取 `usage` / `stop` 事件 | `streamAssistant` | 已有 `usage_test.go` 覆盖累加；补：多次 usage 事件取最后一次 |
| D6 | 流中途取消：已收齐的 tool_use 返回给上层补「cancelled」结果 | `streamAssistant` / `failOpenTools` | 已有 `TestRunTurnAbortEmitsCancelled`；补：工具调用流到一半取消 |

## E. 工具执行

| 编号 | 机制 | 代码 | 验证 |
|---|---|---|---|
| E2 | 编排：按到达顺序分段，连续的「只读且可并行」工具并行（上限 10），其余串行；结果按原顺序写回；未知工具 → 错误结果；工具 panic → 「tool panicked」 | `tools/orchestrate.go` | 补：分段、并发上限、顺序、未知工具、panic |
| E3 | 并行判定：Bash 按命令白名单判断只读（含 git 只读子命令、`sed -i` 除外、含 `cd`/换行判写）；平台 autoai-host 工具（裸名）一律串行；插件 MCP 工具按 `readOnlyHint` | `bash.go` / `mcpTool` | 已有 `TestBashReadOnlyInput`、`TestMCPToolNameAndReadOnly`、`TestMCPReadOnlyHint` |
| E4 | 工具结果：非 Read 结果超过 50000 字符写到工作区 `.autoai/tool-results/<toolUseId>.txt`，模型看到预览与路径；工具自身输出截到 32000 字符 | `appendToolResult` / `PersistIfLarge` / `truncateResult` | 已有 `TestPersistIfLargeSkipsRead`；补：超限落盘内容 |
| E5 | 编排未返回某个调用 → 错误结果「tool did not run」 | `runToolCalls` | 补 |
| E6 | Skill 工具成功后记住该技能，压缩后恢复 | `runToolCalls` / `rememberSkill` | 补：压缩后上下文含该技能正文 |
| E7 | 每次调用把当前 tool_use id 写进工具上下文；Read 据此记录 tool_use → 路径 | `orchestrate.runOne` / `files.go` | 已有 `TestForgetClearedReadsRestoresReadability` 间接覆盖 |
| E8 | 工具上下文是会话视图：env 不含模型凭据，带插件目录键；CWD、Desktop、技能、已读缓存、插件动作执行器（未注入时报未配置） | `toolContext` | 已有 `TestToolEnvOmitsModelCredentials`、`TestOpenProjectsPluginDirEnv`、`TestRuntimeAdaptersEquivalent` |
| E10 | 文件工具：先读后改、改后可连续编辑、外部改动要求重读、只读片段要求整读、大文件要求分段、重复读同一窗口返回「未变化」提示、路径不存在时推荐相近文件 | `tools/files.go` / `readstate.go` | 已有 `files_test.go`、`readstate_edit_test.go` 全部 |
| E11 | `Emit` 经 autoai-host；ListTerminals / OpenUrl / Browser* / Computer* 经 computer MCP（插件 `.mcp.json` 声明）；可选 `deviceId` 按次选机（缺省会话绑定）；调用 computer 工具不推页签；执行时通过 `HostToolContext()` 取会话工具上下文 | `channel/host_rpc.go` / `tools/desktop_helpers.go` | `TestBrowserToolsServedByComputerMCP`、`TestCallWithPluginMCPViewDoesNotEmitPluginCall`、`TestHostToolsCatalog`、`TestResolveDesktop`、`TestFilterRemoteByCaps` |

## F. 上下文管理

| 编号 | 机制 | 代码 | 验证 |
|---|---|---|---|
| F1 | 工具结果预算：单条 tool_result 超过 50000 字符截断并加后缀，每次压缩检查都执行 | `applyToolResultBudget` | 已有 `TestToolResultBudget` |
| F2 | 自动压缩阈值 = 窗口（`AGENTLOOP_CONTEXT_WINDOW`，由 llm 服务商 `contextWindow` 写入；未写时回退 1000000）− min(输出上限, 20000) − 13000；token 数取上次 API 输入 token，没有时按字符估算；`DISABLE_COMPACT` / `DISABLE_AUTO_COMPACT` 关闭（会话 env 优先，回退进程 env） | `shouldAutoCompact` / `contextWindow` / `envTruthy` | 已有 `TestShouldAutoCompactThreshold`、`TestCompactCycleKeepsHistoryWithoutContextPressure` |
| F3 | 清理旧工具结果：只在有压力或强制压缩时执行；可清理工具调用数 ≥ 12 时，保留最近 3 个，其余清成占位文本（限 Read/Bash/Grep/Glob/WebSearch/WebFetch/Edit/Write/NotebookEdit，且原结果 ≥ 400 字符，同时去掉截图） | `microcompact` | 已有 `TestMicrocompactBelowThresholdKeepsBash`、`TestMicrocompactClearsOldIncludingRead` |
| F4 | Read 结果被清理或截断后，丢掉该路径的去重记录，再读同一文件返回全文 | `forgetClearedReads` | 已有 `TestForgetClearedReadsRestoresReadability` |
| F5 | 摘要压缩：压缩提示词（纯文本、analysis + summary、可带自定义指令），输出上限 20000；摘要请求本身过长 → 丢最早 20% 的 API 轮次并加标记，最多重试 3 次 | `compactConversation` / `compact_prompt.go` / `truncateHeadForPTLRetry` | 已有 `TestTruncateHeadForPTLRetry`、`TestFormatCompactSummaryStripsAnalysis` |
| F6 | 压缩后上下文 = 边界 system 消息 + 摘要用户消息 + 恢复的最近读过的文件（≤5 个、每个 ≤5000 token、合计 ≤50000，跳过 AGENTS/README/CLAUDE） + 已调用技能（按技能名去重保留最近一次正文，新的在前、每个 ≤5000、合计 ≤25000；压缩成功后账本收敛为去重列表）；已读缓存清空后为恢复的文件重新登记（前 2000 行）；上次输入 token 归零 | `compactConversation` / `restorePostCompact` / `restoreInvokedSkills` / `rememberSkill` | 已有 `TestRestorePostCompactInjectsReadFiles`、`TestRememberSkillDedupesByName`、`TestRestoreInvokedSkillsDedupesDuplicates`、`TestCompactRestoresEachSkillOnce` |
| F7 | 自动压缩连续失败 3 次后本会话不再自动压缩，强制压缩不受限；成功一次计数归零 | `applyCompactCycle` | 已有 `TestAutoCompactStopsAfterConsecutiveFailures` |
| F8 | 发给模型的消息投影：丢掉 system 类型消息；连续 assistant 合并为一条；同 id tool_use 去重；只收属于本轮的 tool_result；缺失的补错误结果；孤儿结果丢弃 | `messagesToLLM` / `coalesceToolRounds` | 已有 `TestMessagesToLLMMergesSplitToolCalls`、`TestMessagesToLLMFillsMissingToolResult`、`TestMessagesToLLMDropsLateOrphanToolResults` |
| F9 | tool_result 里的截图随消息发给模型（OpenAI 协议下攒到连续工具结果之后的一条用户多模态消息） | `messagesToLLM` / `llm/openai.go` | 已有 `llm/stream_test.go` 相关用例 |

## G. 事件、用量与持久化

| 编号 | 机制 | 代码 | 验证 |
|---|---|---|---|
| G1 | `conversation.delta` 数据：`action`（added/updated）、`messageStage`（normal / tool_call / tool_result）、`index`、`message`（type、uuid、role、content 块；system 消息额外带 `content` 文本）、可选 `sessionUsage` / `contextUsage` | `emitDelta` / `envelopeMap` | 补：事件序列金样（见下文「金样」） |
| G2 | `turn.terminal` 数据：`status`、`reason`、`resultText`、`sessionUsage`、`contextUsage`；发出前结算进行中的计时片段 | `emitTerminal` | 补：金样 |
| G3 | `permission.request` 由 channel 改写为 runner 权限事件字段（requestId / title / toolCallId / message / input），kind 为 terminal | `dispatchLoopEvent` / `loopPermissionData` | 补：channel 层字段映射 |
| G4 | 信封字段：`runId` 恒为 main，`turnId` 每轮新 uuid，`agentName` 为用户 id，`seq` 按会话递增 | `dispatchLoopEvent` | 补 |
| G5 | 下标：从快照消息数开始单调递增；流式更新复用同一下标 | `takeIndex` | 补：续聊会话首条新消息的下标 |
| G6 | `sessionUsage` 是完整 camelCase 字段集：输入/输出 token 累加，cache 字段沿用种子值；API / 工具 / 活跃耗时按片段累加，展示时含进行中片段；全零时不附带 | `addUsage` / `addDurationMs` / `sessionUsageForEmit` | 已有 `usage_test.go` 全部 7 个 |
| G7 | `contextUsage` = 上次 API 输入 token ÷ 有效窗口，百分比保留一位小数 | `contextUsageForEmit` | 已有 `TestContextUsageForEmit` |
| G8 | 挂起的权限请求在浏览器重新附着时重放；应答从控制面 JSON 解析 | `ReplayPendingPermissions` / `RespondPermissionMap` | channel / Cursor CreatePlan 路径覆盖 |
| G9 | 落库：除 `query.progress` / `tool.progress` 外的事件同步落库；同一 (run, index) 的 `message_updated` 只保留最新一条且保留首次写入时间 | `channel` `pushEnvelope` / `store.PersistSessionEvent` | 补：store 层测试 |
| G10 | 历史重建：按 run 分桶折叠 delta，下标缺口补空槽，越界 remove 忽略；冷启动上下文 = main 的非空槽消息；`sessionUsage` 取 terminal / meta 的累计值 | `store.rebuildCompactedReplaySlotsByRun` / `RebuildSessionMessages` / `createRuntimeSnapshot` | 补：store 层测试（目前没有任何覆盖） |
| G11 | 前端回放分页按 main 消息下标切片 | `store.LoadCompactedReplayPage` | 补 |

## H. 系统提示词

| 编号 | 机制 | 代码 | 验证 |
|---|---|---|---|
| H1 | 组成：内置基线 + `# Session rules`（`SessionContext`）+ `# Environment`（工作目录、日期、git、AGENTS.md ≤32000、`# Working environments` 仅稳定 id/label 与绑定说明及 `deviceId` 用法，online/caps 走 ListTerminals）+ `# Memory`（`## Notes`=`AUTOAI_MEMORY` 分层正文）+ 技能索引（描述 ≤160）+ 工具索引（首句 ≤240）。Cursor 每轮前缀同样附带 Working environments 与 Memory。用户级 `PROMPT_*`：空=默认；`PROMPT_BASELINE` / `PROMPT_SESSION_RULES` 整段替换（rules 后仍附 SessionContext）；`PROMPT_ENVIRONMENT` / `PROMPT_SKILLS_NOTE` / `PROMPT_TOOLS_NOTE` 追加。五键进 SessionEnv、不进 Session environment 的 `KEY=value` | `prompt.go` / `memory.go` / `tools/workspace_prompt.go` / `kernel/prompt_sections.go` | `prompt_test.go`、`workspace_prompt_test.go`、`prompt_sections_test.go` |
| H2 | 注入提示词的 AGENTS.md、MEMORY.md 记为已读，模型可直接 Edit | `rememberWorkspaceDocs` / `rememberBotMemory` | 已有 `TestAgentsMdEditableWithoutRead`、`TestMemoryEditableWithoutRead` |
| H3 | 重建时机：打开会话、`ApplyRuntimeSnapshot`、MCP 连接完成 | `rebuildSystemPrompt` 调用点 | 已有 `TestSystemPromptRebuildsOnConfigChange` |

## I. 模型层（本次重构不动，作为契约记录）

| 编号 | 机制 | 验证 |
|---|---|---|
| I1 | 429/529 最多重试 3 次，优先 `Retry-After`，否则指数退避，单次等待 ≤30s；耗尽后返回限流错误 | 已有 `TestDoStreamPOSTRetries429`、`TestClassifyHTTPError` |
| I2 | 多家网关的「上下文过长」文案统一识别为 `ErrPromptTooLong` | 已有 `TestClassifyHTTPError` |
| I3 | OpenAI 协议：chat/completions 与 responses 端点选择、思考模板开关与不支持时去掉重试、reasoning 回传、think 标签拆分、空格保留、空 content 用空串 | 已有 `llm/stream_test.go` 全部 |
| I4 | `cursor` 协议不由 agentloop 承接 | 已有 `TestNewStreamerRejectsCursor` |

---

## 已知缺陷（重构中修复，修复后按新行为写测试）

| 缺陷 | 现状 | 修复后的验收 |
|---|---|---|
| 已修：`/clear`、压缩结果、max_tokens 续写提示只改内存不落库 | `context.checkpoint`（fromIndex + 当时完整模型上下文，只落库不推浏览器）；续写提示为 `isMeta` delta | `TestColdStartMatchesWarmContext`：clear / compact / max_tokens / ptl_recover 冷启动与暖会话请求一致 |
| 已修：预算截断与清理旧结果直接改写 `s.messages`，不发事件 | 预算截断只在 `toLLMMessages` 投影里做；microcompact 改写后若压缩没跑成，发检查点 | `TestColdStartMatchesWarmContext/microcompact_then_compact_fails` |
| 已修：`nextIndex` 按非空槽数计算 | `RuntimeConfigSnapshot.NextIndex` = 含缺口的真实槽位数 | `TestRebuildRuntimeContextGapNextIndex` |
| 已修：每个 `text_delta` 同步落库 | 2000 token 回复约 2000 次查询加更新 | 合并后每轮 `message_updated` 落库次数为几十次 |
| 已修：`HostToolContext` 与正在执行的轮次并发读写会话字段 | 运行时配置为只读快照 `runtimeConfig` | `TestHostToolContextConcurrentWithModeSwitch`；有 cgo 的环境补跑 `go test -race` |
| 已修：冷启动时消息正文首尾空白被裁掉 | `blockFromMap` 原样取 text | `TestColdStartMatchesWarmContext/max_tokens` |

---

## 金样：重构前后逐事件对比

`apps/server/internal/agentloop/golden_test.go`（`TestGolden`）用脚本化 Streamer 跑每个场景，每轮记录两样东西写进 `testdata/golden/<场景>.json`：

1. **出站事件序列**：type、kind、turn（t1/t2…）、run 与完整 data。归一化：去掉 uuid、用量、时间戳；工作区路径记为 `$WS`、日期记为 `$DATE`、随机 id 记为 `$UUID`；同一下标的连续 delta 折成一条（保留首个 action 与最后的 message），连续相同的进度阶段折成一条。流式切片粒度与节流节奏因此不进金样。
2. **模型请求**：kind（main / compact）、MaxTokens、工具名单、完整 Messages；system 首次出现记全文（内置基线记为 `$DEFAULT_PROMPT`），之后未变记 `<same>`。

验收：`go test ./internal/agentloop -run TestGolden` 零差异。行为有意变化时（修上面的已知缺陷）用 `-update-golden` 重写，并在提交说明里写清哪些场景、哪些事件变了。

场景：text_only、text_then_tool、parallel_reads、mixed_serial、tool_error、max_tokens、empty_output、ptl_recover、ptl_fail、rate_limited、model_error、cancel_mid_stream、cancel_during_tools、panic、clear、compact、compact_empty、slash_skill、skill_tool_then_compact、resume_dangling、exit_plan_allow、exit_plan_deny、auto_compact、auto_compact_fail。

配套单测：`tools/orchestrate_test.go`（分段、并发上限、顺序、未知工具、panic、ToolUseID），`common/store/session_replay_test.go`（delta 折叠、插入删除、缺口、只取 main、回放字段、分页），`channel/turn_terminal_test.go`（empty_output 改写、权限字段映射）。

## 端到端验证（远控）

按 desktop 插件 `skills/desktop/SKILL.md` 打开远控画面，在用户浏览器里走一遍：

1. 纯文本提问：正文流式出现，结束后状态回到空闲，标题生成。
2. 让模型读两个文件再改一个：读取并行、修改串行，工具行状态正确。
3. 长命令执行中点停止：状态变为已中断，残留进程被清掉（会话终端 `ps` 确认）。
4. 输入 `/compact`：出现压缩进度，之后对话可继续；刷新页面，历史完整。
5. 刷新页面重新附着：历史与用量圆环一致。
6. 在页面上下文给 WebSocket 消息计数，统计一轮回复里 `conversation.delta` 的 `message_updated` 条数，记录重构前后数值。

结论附截图与计数。
