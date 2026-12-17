import { parseApiResponse } from '@/shared/api'
import { sessionApiUrl } from '@/shared/sessionApiUrl'
import type { SessionReplayHistoryMessage } from '@/features/chat/ws/types'
import type { BotRailSummary } from './projectBotEntries'

const RAIL_PAGE_LIMIT = 100
const ROUND_MESSAGE_LIMIT = 500

function railUrl(
  sessionId: string,
  opts?: {
    before?: string
    from?: string
    beforeExclusive?: string
    rail?: boolean
    full?: boolean
    limit?: number
  },
): string {
  return sessionApiUrl('/api/sessions/replay', sessionId, {
    compact: '1',
    limit: String(opts?.limit ?? RAIL_PAGE_LIMIT),
    before: opts?.before?.trim() || opts?.beforeExclusive?.trim() || undefined,
    from: opts?.from?.trim() || undefined,
    rail: opts?.rail ? '1' : undefined,
    full: opts?.full ? '1' : undefined,
  })
}

function parseSummary(row: unknown): BotRailSummary | null {
  if (!row || typeof row !== 'object') return null
  const item = row as Record<string, unknown>
  const kind = typeof item.kind === 'string' ? item.kind.trim() : ''
  if (
    kind !== 'user' &&
    kind !== 'bot' &&
    kind !== 'notice' &&
    kind !== 'beat' &&
    kind !== 'work'
  ) {
    return null
  }
  return {
    id: typeof item.id === 'string' ? item.id : '',
    kind: kind as BotRailSummary['kind'],
    title: typeof item.title === 'string' ? item.title : '',
    lead: typeof item.lead === 'string' ? item.lead : '',
    outcome: typeof item.outcome === 'string' ? item.outcome : '',
    toolCount: Number.isFinite(Number(item.toolCount)) ? Number(item.toolCount) : 0,
    at: typeof item.at === 'string' ? item.at : '',
    from: typeof item.from === 'string' ? item.from : '',
    before: typeof item.before === 'string' ? item.before : '',
  }
}

/** 岗位轨一页摘要。 */
export async function fetchBotRailPage(opts: {
  sessionId: string
  before?: string
  signal?: AbortSignal
}): Promise<{ entries: BotRailSummary[]; hasMore: boolean; nextBefore: string }> {
  const res = await fetch(railUrl(opts.sessionId, { before: opts.before, rail: true }), {
    signal: opts.signal,
  })
  const data = await parseApiResponse<Record<string, unknown>>(res)
  const raw = data && typeof data === 'object' ? data : {}
  const entries: BotRailSummary[] = []
  if (Array.isArray(raw.entries)) {
    for (const row of raw.entries) {
      const item = parseSummary(row)
      if (item) entries.push(item)
    }
  }
  return {
    entries,
    hasMore: !!raw.hasMore,
    nextBefore: typeof raw.nextBefore === 'string' ? raw.nextBefore : '',
  }
}

/** 点开一轮：from 含首条，before 不含下一轮首条。 */
export async function fetchBotRoundMessages(opts: {
  sessionId: string
  from?: string
  before?: string
  signal?: AbortSignal
}): Promise<SessionReplayHistoryMessage[]> {
  const res = await fetch(
    railUrl(opts.sessionId, {
      from: opts.from,
      beforeExclusive: opts.before,
      limit: ROUND_MESSAGE_LIMIT,
      full: true,
    }),
    { signal: opts.signal },
  )
  const data = await parseApiResponse<Record<string, unknown>>(res)
  const raw = data && typeof data === 'object' ? data : {}
  if (!Array.isArray(raw.messages)) {
    throw new Error('岗位轮详情缺少 messages[]')
  }
  return raw.messages as SessionReplayHistoryMessage[]
}
