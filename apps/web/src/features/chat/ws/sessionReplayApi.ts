import { parseApiResponse } from '@/shared/api'
import { sessionApiUrl } from '@/shared/sessionApiUrl'
import type { ChatTranscriptStore } from './ChatTranscriptStore'
import type { SessionReplayHistoryMessage, SessionReplayPage } from './types'
import { parseTimelineUnits } from './timelineUnits'

/** compact 分页每页条数（摘要页；工具保留标题短入参）。 */
const SESSION_REPLAY_PAGE_LIMIT = 50

/** 展开工具时一次拉齐 call/result 所需条数。 */
const SESSION_REPLAY_DETAIL_LIMIT = 8

/** 分片 apply 每批条数，避免长会话卡主线程。 */
const SESSION_REPLAY_APPLY_CHUNK = 40

/**
 * 拼装会话历史 compact 回放 URL（仅 sessionId；归属由后端 ResolveSessionOwnerAgent）。
 * 勿拼 agent：冷启动占位 agent 与 owner 不一致会 409，历史整页空白。
 */
function buildSessionReplayUrl(
  sessionId: string,
  opts?: {
    before?: string
    from?: string
    limit?: number
    full?: boolean
  },
): string {
  return sessionApiUrl('/api/sessions/replay', sessionId, {
    compact: '1',
    limit: String(opts?.limit ?? SESSION_REPLAY_PAGE_LIMIT),
    before: opts?.before?.trim() || undefined,
    from: opts?.from?.trim() || undefined,
    full: opts?.full ? '1' : undefined,
  })
}

/** 解析快照下标；兼容 JSON number / 数字字符串。 */
function parseHistoryMessageIndex(value: unknown): number {
  if (typeof value === 'number' && Number.isFinite(value)) {
    return Math.trunc(value)
  }
  if (typeof value === 'string' && value.trim() !== '') {
    const n = Number(value)
    if (Number.isFinite(n)) return Math.trunc(n)
  }
  return -1
}

/**
 * 拉取一页 compact 历史 items 快照（v4；过渡期仍接受 messages[]）。
 * 默认摘要；full 时下发工具入参/结果原文（展开用）。
 */
export async function fetchSessionReplayPage(opts: {
  sessionId: string
  before?: string
  from?: string
  limit?: number
  full?: boolean
  signal?: AbortSignal
}): Promise<SessionReplayPage> {
  const url = buildSessionReplayUrl(opts.sessionId, {
    before: opts.before,
    from: opts.from,
    limit: opts.limit,
    full: opts.full,
  })
  const res = await fetch(url, { signal: opts.signal })
  const data = await parseApiResponse<Record<string, unknown>>(res)
  const raw = data && typeof data === 'object' ? data : {}
  const items = Array.isArray(raw.items)
    ? raw.items
    : Array.isArray(raw.messages)
      ? raw.messages
      : null
  if (!items) {
    const hasEnvelopes = Array.isArray(raw.envelopes)
    throw new Error(
      hasEnvelopes
        ? '历史协议不匹配：服务端仍返回 envelopes，请升级 gateway 后重试'
        : '历史协议不匹配：响应缺少 items[]',
    )
  }
  return {
    messages: items as SessionReplayHistoryMessage[],
    units: parseTimelineUnits(raw.units),
    hasMore: !!raw.hasMore,
    nextBefore: typeof raw.nextBefore === 'string' ? raw.nextBefore : '',
  }
}

/** 展开工具：从该条游标起拉一小段全文。 */
export function fetchSessionReplayToolDetail(opts: {
  sessionId: string
  from: string
  signal?: AbortSignal
}): Promise<SessionReplayPage> {
  return fetchSessionReplayPage({
    sessionId: opts.sessionId,
    from: opts.from,
    limit: SESSION_REPLAY_DETAIL_LIMIT,
    full: true,
    signal: opts.signal,
  })
}

/**
 * 空闲时让出主线程，再继续下一批 apply。
 * 优先 requestIdleCallback，否则 setTimeout(0)。
 */
function yieldReplayApplyChunk(): Promise<void> {
  return new Promise((resolve) => {
    const ric = (
      window as Window & {
        requestIdleCallback?: (
          cb: () => void,
          opts?: { timeout: number },
        ) => number
      }
    ).requestIdleCallback
    if (typeof ric === 'function') {
      ric(() => resolve(), { timeout: 32 })
      return
    }
    setTimeout(resolve, 0)
  })
}

/**
 * 按返回顺序写入历史终态快照。
 * 有合法 index 时 placeAt（对齐续跑）；否则按该 run 已写入条数追加。
 */
export async function applyHistoryMessagesChunked(
  messages: SessionReplayHistoryMessage[],
  opts: {
    shouldContinue: () => boolean
    chunkSize?: number
    currentAgent?: string
    store: ChatTranscriptStore
  },
): Promise<boolean> {
  const list = Array.isArray(messages) ? messages : []
  const chunkSize = opts.chunkSize ?? SESSION_REPLAY_APPLY_CHUNK
  const fallbackAgent =
    typeof opts.currentAgent === 'string' ? opts.currentAgent.trim() : ''
  const store = opts.store
  /** 各 run 已成功写入条数，供缺 index 时顺序追加。 */
  const writtenByRun = new Map<string, number>()
  let placed = 0

  for (let i = 0; i < list.length; i++) {
    if (!opts.shouldContinue()) return false
    const item = list[i]
    if (!item || typeof item !== 'object') continue
    if (item.message == null) continue
    const runId =
      typeof item.runId === 'string' && item.runId.trim()
        ? item.runId.trim()
        : 'main'
    const runBuffer = store.ensureRunBuffer(runId)
    let index = parseHistoryMessageIndex(item.index)
    if (index < 0) {
      index = writtenByRun.get(runId) ?? 0
    }
    const sourceAgent =
      (typeof item.agentName === 'string' && item.agentName.trim()) ||
      fallbackAgent
    const ts = typeof item.ts === 'string' ? item.ts : ''
    const cursor = typeof item.cursor === 'string' ? item.cursor.trim() : ''
    store.placeHistoryMessage(runBuffer, index, {
      message: item.message,
      sourceAgent,
      scheduledTrigger: item.scheduledTrigger === true,
      beat: typeof item.beat === 'string' ? item.beat : '',
      ts,
      arrivalSeq: store.nextEventClock(),
      cursor: cursor || undefined,
      historySummary: item.summary === true,
    })
    writtenByRun.set(runId, (writtenByRun.get(runId) ?? 0) + 1)
    placed += 1
    if ((i + 1) % chunkSize === 0) {
      await yieldReplayApplyChunk()
    }
  }
  if (!opts.shouldContinue()) return false
  if (list.length > 0 && placed === 0) {
    throw new Error('历史快照无法写入：items 均缺少可用 message')
  }
  return true
}
