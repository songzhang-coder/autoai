/**
 * 助手 IM 历史：独立 bot_im_messages，末尾分页（与 live 气泡 id 对齐）。
 */
import { parseApiResponse } from '@/shared/api'
import { sessionApiUrl } from '@/shared/sessionApiUrl'
import type { BotImLiveMessage } from './botImLive'

const PAGE_LIMIT = 100

function asMessage(row: unknown): BotImLiveMessage | null {
  if (!row || typeof row !== 'object') return null
  const m = row as Record<string, unknown>
  const id = String(m.id || '').trim()
  if (!id) return null
  return {
    id,
    role: String(m.role || 'assistant'),
    type: String(m.type || 'text'),
    text: String(m.text || ''),
    media: m.media && typeof m.media === 'object' ? (m.media as BotImLiveMessage['media']) : null,
    meta: m.meta && typeof m.meta === 'object' ? (m.meta as BotImLiveMessage['meta']) : null,
    at: String(m.at || ''),
  }
}

/** 拉一页 IM 历史（bot_im_messages 末尾分页）。 */
export async function fetchBotImPage(opts: {
  sessionId: string
  before?: string
  limit?: number
  signal?: AbortSignal
}): Promise<{ messages: BotImLiveMessage[]; hasMore: boolean; nextBefore: string }> {
  const sid = String(opts.sessionId || '').trim()
  if (!sid) return { messages: [], hasMore: false, nextBefore: '' }
  const res = await fetch(
    sessionApiUrl('/api/sessions/replay', sid, {
      compact: '1',
      botIm: '1',
      limit: String(opts.limit ?? PAGE_LIMIT),
      before: opts.before?.trim() || undefined,
    }),
    { signal: opts.signal },
  )
  const data = await parseApiResponse<Record<string, unknown>>(res)
  const raw = data && typeof data === 'object' ? data : {}
  const messages: BotImLiveMessage[] = []
  if (Array.isArray(raw.messages)) {
    for (const row of raw.messages) {
      const msg = asMessage(row)
      if (msg) messages.push(msg)
    }
  }
  return {
    messages,
    hasMore: !!raw.hasMore,
    nextBefore: typeof raw.nextBefore === 'string' ? raw.nextBefore : '',
  }
}
