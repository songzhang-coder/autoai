/**
 * 宿主信封入口：一条下行信封 → 宿主状态。
 *
 * 两条传输共用一个入口：
 *   - 网页传输：webHostRuntime 收到 WS 信封后调用；
 *   - 桌面传输：Rust 收到信封后 eval `window.autoaiChatEnvelope`，宿主把它注册成本函数。
 *
 * 分发：
 *   1) 会话聊天状态：按 sessionId 交给 chatSessions（时间线、回合状态）；
 *   2) 会话级宿主状态：env 回填底栏字段、LLM 自动标题、首次见到会话刷新左栏；
 *   3) 会话 env 变更广播；
 *   4) 插件调用：plugin.call 转给已挂载的页签内容。
 */

import { chatSessions } from '@/features/chat/session/chatSessions'
import { applyBotImLiveEnvelope } from './bot-timeline/botImLive'
import { applyVoiceUtteranceEnvelope } from './bot-timeline/voiceUtteranceLive'
import { emitBotWakeChanged } from './botWakeBus'
import { applySessionEnvelopeState } from './hostSessionEnvelope'
import { applyPluginCallEnvelope } from './pluginCalls'
import { emitSessionEnvChanged } from './sessionEnvBus'

function applySessionEnvChanged(raw: Record<string, unknown>): void {
  if (raw.type !== 'session.env.changed') return
  const sessionId = typeof raw.sessionId === 'string' ? raw.sessionId.trim() : ''
  const data = raw.data && typeof raw.data === 'object' ? (raw.data as Record<string, unknown>) : {}
  const env = data.env
  if (!sessionId || !env || typeof env !== 'object') return
  const patch: Record<string, string> = {}
  for (const [key, value] of Object.entries(env as Record<string, unknown>)) {
    patch[key] = value == null ? '' : String(value)
  }
  emitSessionEnvChanged(sessionId, patch)
}

function applyBotWakeEnvelope(raw: Record<string, unknown>): void {
  if (raw.type !== 'bot.wake.changed') return
  const data = raw.data && typeof raw.data === 'object' ? (raw.data as Record<string, unknown>) : {}
  const id = typeof data.id === 'string' ? data.id.trim() : ''
  if (!id) return
  const wakeBlocks: Record<string, string> = {}
  const rawBlocks = data.wakeBlocks
  if (rawBlocks && typeof rawBlocks === 'object') {
    for (const [key, value] of Object.entries(rawBlocks as Record<string, unknown>)) {
      const k = String(key || '').trim()
      const v = value == null ? '' : String(value).trim()
      if (k && v) wakeBlocks[k] = v
    }
  }
  const wakeCron: Array<{ id: string; expr: string; tz?: string; text?: string }> = []
  const rawCron = data.wakeCron
  if (Array.isArray(rawCron)) {
    for (const item of rawCron) {
      if (!item || typeof item !== 'object') continue
      const row = item as Record<string, unknown>
      const cid = typeof row.id === 'string' ? row.id.trim() : 'default'
      const expr = typeof row.expr === 'string' ? row.expr.trim() : ''
      if (!expr) continue
      wakeCron.push({
        id: cid || 'default',
        expr,
        tz: typeof row.tz === 'string' ? row.tz.trim() : undefined,
        text: typeof row.text === 'string' ? row.text.trim() : undefined,
      })
    }
  }
  emitBotWakeChanged({
    id,
    sessionId:
      (typeof data.sessionId === 'string' ? data.sessionId.trim() : '') ||
      (typeof raw.sessionId === 'string' ? raw.sessionId.trim() : ''),
    nextWakeAt: typeof data.nextWakeAt === 'string' ? data.nextWakeAt.trim() : '',
    wakeText: typeof data.wakeText === 'string' ? data.wakeText.trim() : '',
    wakeBlocks,
    wakeCron,
  })
}

/** 宿主唯一信封入口。 */
export function applyHostEnvelope(raw: unknown): void {
  if (!raw || typeof raw !== 'object') return
  const envelope = raw as Record<string, unknown>
  chatSessions.dispatch(envelope)
  applySessionEnvelopeState(envelope)
  applySessionEnvChanged(envelope)
  applyBotWakeEnvelope(envelope)
  applyPluginCallEnvelope(envelope)
  // 助手 IM：与 /api/sessions/replay?botIm=1 同源规则，WS 即时追加。
  applyBotImLiveEnvelope(envelope)
  // 通话转写：只进通话页签，不混进 IM。
  applyVoiceUtteranceEnvelope(envelope)
}
