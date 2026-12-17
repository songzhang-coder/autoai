package kernel

import (
	"regexp"
	"strings"
)

// BotCompactTokens 助手本尊自动压缩的上下文占用上限。
const BotCompactTokens = 150_000

// MaxPromptTurns 单次用户回合内模型轮次上限。
// 每一次模型回复计 1 轮（含仅 tool_use 或最终纯文本）；触顶先 compact 再续跑。
const MaxPromptTurns = 50

// CompactContinuePrompt 满轮次压缩后自动续跑的用户正文（普通会话）。
const CompactContinuePrompt = "继续完成当前任务。上下文已压缩，按摘要与工作区现状接着做。"

// BotCompactContinuePrompt 本尊满轮次压缩后的续跑正文：以岗位台账为准，已完成项不再重做。
const BotCompactContinuePrompt = "继续岗位职责。上下文已压缩：按 Memory「岗位台账」与摘要续跑；「今日已完成」中的项本回合不再执行。"

// DutyLedgerTitle MEMORY.md 中本尊压缩台账的二级标题（L2，逐轮注入）。
const DutyLedgerTitle = "岗位台账"

const (
	// TaskReportEnded 长任务正常收口。
	TaskReportEnded = "ended"
	// TaskReportStopped 用户点停止。
	TaskReportStopped = "stopped"
	// TaskReportMaxTurns 压缩失败等无法续跑时的回报。
	TaskReportMaxTurns = "max_turns"
	// TaskReportFailed 长任务回合在启动前或运行中出错，没有走到正常收口。
	TaskReportFailed = "failed"
)

// 对齐 TS src/infra/services/compact/prompt.ts，AgentLoop 与 Cursor ACP 共用。

const noToolsPreamble = `CRITICAL: Respond with TEXT ONLY. Do NOT call any tools.

- Do NOT use Read, Bash, Grep, Glob, Edit, Write, or ANY other tool.
- You already have all the context you need in the conversation above.
- Tool calls will be REJECTED and will waste your only turn — you will fail the task.
- Your entire response must be plain text: an <analysis> block followed by a <summary> block.

`

const detailedAnalysisInstructionBase = `Before providing your final summary, wrap your analysis in <analysis> tags to organize your thoughts and ensure you've covered all necessary points. In your analysis process:

1. Chronologically analyze each message and section of the conversation. For each section thoroughly identify:
   - The user's explicit requests and intents
   - Your approach to addressing the user's requests
   - Key decisions, technical concepts and code patterns
   - Specific details like:
     - file names
     - full code snippets
     - function signatures
     - file edits
   - Errors that you ran into and how you fixed them
   - Pay special attention to specific user feedback that you received, especially if the user told you to do something differently.
2. Double-check for technical accuracy and completeness, addressing each required element thoroughly.`

const baseCompactPrompt = `Your task is to create a detailed summary of the conversation so far, paying close attention to the user's explicit requests and your previous actions.
This summary should be thorough in capturing technical details, code patterns, and architectural decisions that would be essential for continuing development work without losing context.

` + detailedAnalysisInstructionBase + `

Your summary should include the following sections:

1. Primary Request and Intent: Capture all of the user's explicit requests and intents in detail
2. Key Technical Concepts: List all important technical concepts, technologies, and frameworks discussed.
3. Files and Code Sections: Enumerate specific files and code sections examined, modified, or created. Pay special attention to the most recent messages and include full code snippets where applicable and include a summary of why this file read or edit is important.
4. Errors and fixes: List all errors that you ran into, and how you fixed them. Pay special attention to specific user feedback that you received, especially if the user told you to do something differently.
5. Problem Solving: Document problems solved and any ongoing troubleshooting efforts.
6. All user messages: List ALL user messages that are not tool results. These are critical for understanding the users' feedback and changing intent.
7. Pending Tasks: Outline any pending tasks that you have explicitly been asked to work on.
8. Current Work: Describe in detail precisely what was being worked on immediately before this summary request, paying special attention to the most recent messages from both user and assistant. Include file names and code snippets where applicable.
9. Optional Next Step: List the next step that you will take that is related to the most recent work you were doing. IMPORTANT: ensure that this step is DIRECTLY in line with the user's most recent explicit requests, and the task you were working on immediately before this summary request. If your last task was concluded, then only list next steps if they are explicitly in line with the users request. Do not start on tangential requests or really old requests that were already completed without confirming with the user first.
                       If there is a next step, include direct quotes from the most recent conversation showing exactly what task you were working on and where you left off. This should be verbatim to ensure there's no drift in task interpretation.

Here's an example of how your output should be structured:

<example>
<analysis>
[Your thought process, ensuring all points are covered thoroughly and accurately]
</analysis>

<summary>
1. Primary Request and Intent:
   [Detailed description]

2. Key Technical Concepts:
   - [Concept 1]
   - [Concept 2]
   - [...]

3. Files and Code Sections:
   - [File Name 1]
      - [Summary of why this file is important]
      - [Summary of the changes made to this file, if any]
      - [Important Code Snippet]
   - [File Name 2]
      - [Important Code Snippet]
   - [...]

4. Errors and fixes:
    - [Detailed description of error 1]:
      - [How you fixed the error]
      - [User feedback on the error if any]
    - [...]

5. Problem Solving:
   [Description of solved problems and ongoing troubleshooting]

6. All user messages:
    - [Detailed non tool use user message]
    - [...]

7. Pending Tasks:
   - [Task 1]
   - [Task 2]
   - [...]

8. Current Work:
   [Precise description of current work]

9. Optional Next Step:
   [Optional Next step to take]

</summary>
</example>

Please provide your summary based on the conversation so far, following this structure and ensuring precision and thoroughness in your response.

There may be additional summarization instructions provided in the included context. If so, remember to follow these instructions when creating the above summary.
`

const botCompactPrompt = `Your task is to summarize this standing-duty assistant (bot) session so it can continue after context compaction.
This is NOT a one-shot coding chat. Session rules are long-running duties; this window may have already finished some of them.

` + detailedAnalysisInstructionBase + `

In <analysis>, keep these apart:
- Standing responsibility (Session rules / daily routines such as morning brief) — reference only; finished items for today belong under 今日已完成, not under Current Work.
- Current window work: user messages, scheduled wake focus, ViewSession / worker results, and actions actually taken in this window.

Your <summary> must use these sections:

1. Standing vs Current:
   - Standing: short bullet list of ongoing duties from Session rules (reference only).
   - Current window: only the work this turn was advancing. Do not copy Standing bullets into Current window.

2. 岗位台账:
   - 日期：YYYY-MM-DD (calendar day of the latest activity)
   - 今日已完成：items finished today with times when known (example: 早报已发 08:40). Keep prior completed items for the same date when still true.
   - 等待中：blocked on a person, decide item, or external result
   - 进行中 worker：session id + one-line state
   - 下次焦点：next wake focus / session.sleep text

3. User messages this window: list every non-tool user message (scheduled wake prompts included).

4. Errors and fixes: brief.

5. Next step: align with Current window and the latest user/scheduled focus. Items listed under 今日已完成 must not appear as next steps.

Here's an example of how your output should be structured:

<example>
<analysis>
[Separate standing duties from this window's actual work; record what already finished today.]
</analysis>

<summary>
1. Standing vs Current:
   - Standing: IM值班；工单；每日 08:30 早报+清理
   - Current window: 处理 #248 决定并回报 SSO 验签阻塞

2. 岗位台账:
   - 日期：2026-11-10
   - 今日已完成：早报已发 08:40；工作区清理
   - 等待中：外部依赖未到；#250 用户定；#251 SSO 验签
   - 进行中 worker：（无）
   - 下次焦点：30 分钟后扫IM/工单

3. User messages this window:
   - 继续岗位职责 / 本轮焦点：夜间不巡检，次日 08:30 早报+清理
   - 我对待决策事项的决定：#248 …

4. Errors and fixes:
   - …

5. Next step:
   - 回报 #251 阻塞并 session.sleep；早报已在今日已完成，不再重做
</summary>
</example>

Please provide your summary based on the conversation so far, following this structure and ensuring precision and thoroughness in your response.

There may be additional summarization instructions provided in the included context. If so, remember to follow these instructions when creating the above summary.
`

const noToolsTrailer = "\n\nREMINDER: Do NOT call any tools. Respond with plain text only — an <analysis> block followed by a <summary> block. Tool calls will be rejected and you will fail the task."

const compactFallbackNote = "本轮起用新的上下文；此前进展见 Memory 与最近一次 Emit session.sleep 的 text。"

const botCompactFallbackNote = "本轮起用新的上下文；按 Memory「岗位台账」与最近一次 Emit session.sleep 的 text 续跑。「今日已完成」中的项本回合不再执行。"

const botCompactResumeRule = "\n续跑规则：以 Memory「岗位台账」与上方摘要为准。台账「今日已完成」中的项本回合不再执行；先处理用户消息与等待项，再 Emit session.sleep。"

var (
	analysisBlockRE  = regexp.MustCompile(`(?s)<analysis>.*?</analysis>`)
	summaryBlockRE   = regexp.MustCompile(`(?s)<summary>(.*?)</summary>`)
	dutyLedgerHeadRE = regexp.MustCompile(`(?mi)^\s*(?:\d+\.\s*)?岗位台账\s*:?\s*$`)
	dutyLedgerNextRE = regexp.MustCompile(`(?m)^\s*\d+\.\s+\S`)
)

// CompactContinueText 按会话策略返回满轮次压缩后的续跑正文。
func CompactContinueText(p CompactPolicy) string {
	if p == CompactBot {
		return BotCompactContinuePrompt
	}
	return CompactContinuePrompt
}

// CompactPrompt 生成普通会话摘要请求正文。customInstructions 非空时追加 Additional Instructions。
func CompactPrompt(customInstructions string) string {
	return CompactPromptFor(CompactNormal, customInstructions)
}

// CompactPromptFor 按会话策略生成摘要请求正文。
func CompactPromptFor(p CompactPolicy, customInstructions string) string {
	base := baseCompactPrompt
	if p == CompactBot {
		base = botCompactPrompt
	}
	prompt := noToolsPreamble + base
	if strings.TrimSpace(customInstructions) != "" {
		prompt += "\n\nAdditional Instructions:\n" + customInstructions
	}
	return prompt + noToolsTrailer
}

// FormatCompactSummary 去掉 analysis，抽出 summary 正文。
func FormatCompactSummary(summary string) string {
	formatted := analysisBlockRE.ReplaceAllString(summary, "")
	if m := summaryBlockRE.FindStringSubmatch(formatted); len(m) == 2 {
		formatted = summaryBlockRE.ReplaceAllString(formatted, "Summary:\n"+strings.TrimSpace(m[1]))
	}
	for strings.Contains(formatted, "\n\n\n") {
		formatted = strings.ReplaceAll(formatted, "\n\n\n", "\n\n")
	}
	return strings.TrimSpace(formatted)
}

// CompactContinuation 把摘要包装成下一轮模型可见的续接说明（普通会话）。
func CompactContinuation(summary string, suppressFollowUpQuestions bool) string {
	return CompactContinuationFor(CompactNormal, summary, suppressFollowUpQuestions)
}

// CompactContinuationFor 按会话策略包装续接说明。
func CompactContinuationFor(p CompactPolicy, summary string, suppressFollowUpQuestions bool) string {
	formatted := FormatCompactSummary(summary)
	if formatted == "" {
		return CompactFallbackNoteFor(p)
	}
	base := "This session is being continued from a previous conversation that ran out of context. The summary below covers the earlier portion of the conversation.\n\n" + formatted
	if p == CompactBot {
		base += botCompactResumeRule
	}
	if suppressFollowUpQuestions {
		if p == CompactBot {
			return base + "\nResume directly from the next step — do not acknowledge the summary, do not recap, do not preface with \"I'll continue\". Skip items listed under 今日已完成."
		}
		return base + "\nContinue the conversation from where it left off without asking the user any further questions. Resume directly — do not acknowledge the summary, do not recap what was happening, do not preface with \"I'll continue\" or similar. Pick up the last task as if the break never happened."
	}
	return base
}

// CompactFallbackNote 摘要失败时的交接句（普通会话）。
func CompactFallbackNote() string {
	return compactFallbackNote
}

// CompactFallbackNoteFor 按会话策略返回摘要失败交接句。
func CompactFallbackNoteFor(p CompactPolicy) string {
	if p == CompactBot {
		return botCompactFallbackNote
	}
	return compactFallbackNote
}

// ExtractDutyLedger 从压缩摘要中抽出「岗位台账」节正文（不含标题行）。
func ExtractDutyLedger(summary string) string {
	text := FormatCompactSummary(summary)
	if text == "" {
		return ""
	}
	loc := dutyLedgerHeadRE.FindStringIndex(text)
	if loc == nil {
		return ""
	}
	rest := text[loc[1]:]
	if next := dutyLedgerNextRE.FindStringIndex(rest); next != nil {
		rest = rest[:next[0]]
	}
	return strings.TrimSpace(rest)
}

// MergeCompactCustom 把已有台账并入摘要附加说明。
func MergeCompactCustom(custom, ledger string) string {
	custom = strings.TrimSpace(custom)
	ledger = strings.TrimSpace(ledger)
	if ledger == "" {
		return custom
	}
	block := "Existing 「岗位台账」 to preserve and update (keep 今日已完成 items for the same date when still true):\n" + ledger
	if custom == "" {
		return block
	}
	return custom + "\n\n" + block
}
