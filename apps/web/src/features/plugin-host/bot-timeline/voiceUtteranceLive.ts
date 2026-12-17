/**
 * 通话转写总线：定稿 voice.utterance → 通话页签；不进助手 IM。
 */

export type VoiceUtterance = {
  id: string
  callId: string
  role: 'user' | 'assistant'
  text: string
  at: string
}

type Listener = (sessionId: string, row: VoiceUtterance) => void

const listeners = new Set<Listener>()

export function subscribeVoiceUtterance(fn: Listener): () => void {
  listeners.add(fn)
  return () => {
    listeners.delete(fn)
  }
}

function emit(sessionId: string, row: VoiceUtterance): void {
  const sid = String(sessionId || '').trim()
  if (!sid || !row.id || !row.text) return
  for (const fn of Array.from(listeners)) fn(sid, row)
}

function rec(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' ? (value as Record<string, unknown>) : {}
}

function str(value: unknown): string {
  return typeof value === 'string' ? value.trim() : ''
}

/** 从宿主信封投影定稿转写。 */
export function applyVoiceUtteranceEnvelope(raw: unknown): void {
  if (!raw || typeof raw !== 'object') return
  const msg = raw as Record<string, unknown>
  if (str(msg.type) !== 'voice.utterance') return
  const sessionId = str(msg.sessionId)
  if (!sessionId) return
  const data = rec(msg.data)
  if (data.final === false) return
  const text = str(data.text)
  if (!text) return
  const role = str(data.role) === 'user' ? 'user' : 'assistant'
  const callId = str(data.callId) || 'call'
  const at = str(msg.ts) || str(msg.timestamp) || new Date().toISOString()
  const lead = text.length > 96 ? [...text].slice(0, 96).join('') : text
  emit(sessionId, {
    id: `voice:${sessionId}:${callId}:${role}:${lead}`,
    callId,
    role,
    text,
    at,
  })
}
