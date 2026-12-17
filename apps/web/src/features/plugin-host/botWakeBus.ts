/**
 * 助手下次醒来块表变更：append 写入后宿主推 bot.wake.changed，
 * 闹钟入口与「下次醒来」面板合并块表，不进会话气泡。
 */

import type { BotWakeCronEntry } from './botListApi'

export type BotWakeChanged = {
  id: string
  sessionId: string
  nextWakeAt: string
  wakeText: string
  wakeBlocks: Record<string, string>
  wakeCron: BotWakeCronEntry[]
}

type Handler = (patch: BotWakeChanged) => void

const handlers = new Set<Handler>()

export function subscribeBotWakeChanged(handler: Handler): () => void {
  if (!handler) return () => {}
  handlers.add(handler)
  return () => {
    handlers.delete(handler)
  }
}

export function emitBotWakeChanged(patch: BotWakeChanged): void {
  const id = String(patch?.id || '').trim()
  if (!id) return
  const next: BotWakeChanged = {
    id,
    sessionId: String(patch.sessionId || '').trim(),
    nextWakeAt: String(patch.nextWakeAt || '').trim(),
    wakeText: String(patch.wakeText || '').trim(),
    wakeBlocks: {},
    wakeCron: Array.isArray(patch.wakeCron) ? patch.wakeCron : [],
  }
  const raw = patch.wakeBlocks
  if (raw && typeof raw === 'object') {
    for (const [key, value] of Object.entries(raw)) {
      const k = String(key || '').trim()
      const v = String(value || '').trim()
      if (k && v) next.wakeBlocks[k] = v
    }
  }
  for (const handler of handlers) {
    try {
      handler(next)
    } catch (err) {
      console.error('[botWakeBus] handler failed', id, err)
    }
  }
}
