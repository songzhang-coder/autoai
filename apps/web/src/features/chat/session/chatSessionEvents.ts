/**
 * ChatSession 的纯事件解析/决策函数（无副作用、可单测）。
 * ChatSession 只负责状态写入与调度；信封字段解析、进度/终止态决策集中在这里。
 */

import type { ToolProgressEntry } from '../ws/ChatTranscriptSnapshot'
import { humanizeSessionError } from './sessionErrorText'
import { parseTurnStageStartedAt, shouldAcceptQueuedPhase } from '../turnStage'

export type TurnStatus = 'idle' | 'running' | 'aborting'

function str(value: unknown): string {
  return typeof value === 'string' ? value.trim() : ''
}

function rec(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' ? (value as Record<string, unknown>) : {}
}

export function isAbortTurnReason(reason: string): boolean {
  return reason === 'aborted_streaming' || reason === 'aborted_tools' || reason === 'interrupted'
}

export type TerminalOutcome = {
  status: 'resolved' | 'cancelled' | 'failed'
  /** 服务端原始原因码（失败时用于判中断）。 */
  reason: string
  /** 可读明细（失败时写入时间线，空串表示无）。 */
  message: string
  /** 状态行提示（仅 failed 非空）。 */
  notice: string
  /** 失败原因为用户中断（不写失败时间线，只给状态行提示）。 */
  aborted: boolean
}

/** turn.terminal 信封 → 终止态与可读提示。 */
export function resolveTerminalOutcome(payload: Record<string, unknown>): TerminalOutcome {
  const rawStatus = str(payload.status)
  const status: TerminalOutcome['status'] =
    rawStatus === 'resolved'
      ? 'resolved'
      : rawStatus === 'cancelled' || rawStatus === 'canceled'
        ? 'cancelled'
        : 'failed'
  const reason = str(payload.reason)
  const resultText = str(payload.resultText)
  if (status !== 'failed') {
    return { status, reason, message: '', notice: '', aborted: false }
  }
  // resultText 是服务端给出的可读明细；没有时退回原因码映射，不能把 model_error 直接抛给用户。
  const message = resultText
    ? humanizeSessionError(resultText)
    : reason
      ? humanizeSessionError(reason, true)
      : ''
  if (isAbortTurnReason(reason)) {
    return {
      status,
      reason,
      message,
      notice: message ? '任务已中断：' + message : '任务已中断',
      aborted: true,
    }
  }
  return {
    status,
    reason,
    message,
    notice: message ? '任务失败：' + message : '任务失败',
    aborted: false,
  }
}

export type SessionErrorOutcome = {
  /** 用于写入时间线的可读文本（空串表示无）。 */
  text: string
  /** 连接断开/runner 退出属良性系统提示，不写失败消息。 */
  benign: boolean
  /** 状态行提示：任务已中断。 */
  notice: string
}

/** session.error 信封 → 时间线文本与状态行提示。 */
export function resolveSessionErrorOutcome(
  runId: string,
  payload: Record<string, unknown>,
): SessionErrorOutcome {
  const message = str(payload.message)
  const text = humanizeSessionError(message)
  const benign =
    runId === 'main' && (text === '会话连接已断开' || text === '会话 runner 已退出')
  const line = humanizeSessionError(message, true)
  return { text, benign, notice: line ? '任务已中断：' + line : '任务已中断' }
}

export type ParsedToolProgress = {
  toolUseId: string
  toolName: string
  entry: ToolProgressEntry
}

/** tool.progress 信封 → 工具进度条目；缺少 toolUseId 返回 null。 */
export function parseToolProgressPayload(payload: Record<string, unknown>): ParsedToolProgress | null {
  const toolUseId = str(payload.toolUseId) || str(payload.tool_use_id)
  if (!toolUseId) return null
  const elapsed = Number(payload.elapsedTimeSeconds)
  const toolName = str(payload.toolName)
  return {
    toolUseId,
    toolName,
    entry: {
      toolName: toolName || 'Bash',
      elapsedTimeSeconds: Number.isFinite(elapsed) ? elapsed : 0,
      totalLines: Number.isFinite(Number(payload.totalLines)) ? Number(payload.totalLines) : 0,
      outputTail:
        typeof payload.outputTail === 'string'
          ? payload.outputTail
          : typeof payload.output === 'string'
            ? payload.output
            : '',
    },
  }
}

export type ParsedBashProgress = ParsedToolProgress

/** conversation 里的 bash / powershell 进度消息 → 工具进度条目；非进度消息返回 null。 */
export function parseBashProgressMessage(msg: Record<string, unknown>): ParsedBashProgress | null {
  if (msg.type !== 'progress') return null
  const data = rec(msg.data)
  if (data.type !== 'bash_progress' && data.type !== 'powershell_progress') return null
  const toolUseId = str(msg.parentToolUseID) || str(msg.toolUseID)
  if (!toolUseId) return null
  const elapsed = Number(data.elapsedTimeSeconds)
  const toolName = data.type === 'powershell_progress' ? 'PowerShell' : 'Bash'
  return {
    toolUseId,
    toolName,
    entry: {
      toolName,
      elapsedTimeSeconds: Number.isFinite(elapsed) ? elapsed : 0,
      totalLines: Number.isFinite(Number(data.totalLines)) ? Number(data.totalLines) : 0,
      outputTail:
        typeof data.output === 'string'
          ? data.output
          : typeof data.fullOutput === 'string'
            ? data.fullOutput
            : '',
    },
  }
}

export type ProgressAction =
  | { kind: 'ignore' }
  | { kind: 'settle' }
  | { kind: 'aborting' }
  | { kind: 'run'; phase: string; toolName: string; startedAt: number }

/** turn.progress 与当前回合态 → 状态机动作（idle / aborting / run）。 */
export function resolveProgressAction(
  turn: TurnStatus,
  stagePhase: string,
  payload: Record<string, unknown>,
): ProgressAction {
  const phase = str(payload.phase)
  if (!phase) return { kind: 'ignore' }
  if (phase === 'idle') return { kind: 'settle' }
  if (phase === 'aborting') {
    if (turn === 'idle') return { kind: 'ignore' }
    return { kind: 'aborting' }
  }
  if (turn === 'aborting') return { kind: 'ignore' }
  if (phase === 'queued' && turn === 'running' && !shouldAcceptQueuedPhase(stagePhase)) {
    return { kind: 'ignore' }
  }
  return {
    kind: 'run',
    phase,
    toolName: str(payload.toolName),
    startedAt: parseTurnStageStartedAt(payload.startedAt),
  }
}
