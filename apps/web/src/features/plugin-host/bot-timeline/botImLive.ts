/**
 * 对标 bot 插件 outbound.TypeFilter：
 * 宿主收到同一路 WS 信封时立刻投影成 IM 气泡追加。
 * 助手侧只认 channel.reply；用户开口与醒来短签仍认 item.completed。
 * channel.ingress 仅忙时 Steer 预览；插件 append 走 bot.wake.changed，不进本表。
 */

export type BotImLiveMessage = {
  id: string
  role: string
  type: string
  text?: string
  media?: {
    path?: string
    url?: string
    name?: string
    mime?: string
    bytes?: number
  } | null
  meta?: {
    title?: string
    callId?: string
    questions?: unknown[]
    answered?: boolean
  } | null
  at?: string
}

const STANDING_WAKE = '继续岗位职责'

type Listener = (sessionId: string, message: BotImLiveMessage) => void

const listeners = new Set<Listener>()

export function subscribeBotImLive(fn: Listener): () => void {
  listeners.add(fn)
  return () => {
    listeners.delete(fn)
  }
}

function emit(sessionId: string, message: BotImLiveMessage): void {
  const sid = String(sessionId || '').trim()
  if (!sid || !message.id) return
  for (const fn of Array.from(listeners)) fn(sid, message)
}

function rec(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' ? (value as Record<string, unknown>) : {}
}

function str(value: unknown): string {
  return typeof value === 'string' ? value.trim() : ''
}

function blocksText(row: Record<string, unknown>): string {
  const inner = row.message && typeof row.message === 'object' ? rec(row.message) : row
  const content = inner.content
  if (!Array.isArray(content)) {
    if (typeof content === 'string') return content.trim()
    return ''
  }
  const parts: string[] = []
  for (const block of content) {
    const b = rec(block)
    const typ = str(b.type)
    if (typ && typ !== 'text') continue
    if (typeof b.text === 'string') parts.push(b.text)
  }
  return parts.join('').trim()
}

function looksLikeWake(text: string): boolean {
  const body = String(text || '').trim()
  if (!body) return false
  if (body === STANDING_WAKE || body === STANDING_WAKE + '。') return true
  if (body.startsWith(STANDING_WAKE + '\n')) return true
  return body.includes('本轮焦点：')
}

function isFormAnswerHead(line: string): boolean {
  const s = String(line || '').trim()
  if (s === '我的回答：' || s.startsWith('我对待决策事项的决定')) return true
  return s.startsWith('我对「') && s.endsWith('的回答：')
}

function groupAnswer(segment: string): string {
  const s = String(segment || '').trim()
  if (s.includes('：')) return s.split('：').pop()?.trim() || ''
  if (s.includes(':')) return s.split(':').pop()?.trim() || ''
  return ''
}

/** 待决策作答带完整题干；IM 只留标题行 + 各题答案。 */
export function compactFormAnswer(text: string): string {
  const body = String(text || '').trim()
  if (!body) return body
  const lines = body.split('\n')
  if (!isFormAnswerHead(lines[0] || '')) return body
  const groups: string[] = []
  let cur: string | null = null
  for (const line of lines.slice(1)) {
    if (line.trim().startsWith('- ')) {
      if (cur != null) groups.push(cur)
      cur = line.trim().slice(2)
    } else if (cur != null) {
      cur = cur + '\n' + line
    }
  }
  if (cur != null) groups.push(cur)
  const answers: string[] = []
  for (const group of groups) {
    const ans = groupAnswer(group)
    if (ans) answers.push(ans)
  }
  const head = (lines[0] || '').trim()
  if (!answers.length) return head
  return head + '\n' + answers.map((a) => `- ${a}`).join('\n')
}

/** 进模型但不进 IM：isMeta、技能短标、技能全文。 */
export function isHiddenUserText(text: string, isMeta = false): boolean {
  if (isMeta) return true
  const body = String(text || '').trim()
  if (!body) return true
  if (body.startsWith('Base directory for this skill:')) return true
  if (body.includes('<skill-loaded>') && body.includes('</skill-loaded>')) {
    let stripped = body
    while (stripped.includes('<skill-loaded>') && stripped.includes('</skill-loaded>')) {
      const start = stripped.indexOf('<skill-loaded>')
      const end = stripped.indexOf('</skill-loaded>', start)
      if (end < 0) break
      stripped = (stripped.slice(0, start) + stripped.slice(end + '</skill-loaded>'.length)).trim()
    }
    if (!stripped) return true
  }
  return false
}

export function normalizeUserImText(text: string, isMeta = false): string | null {
  if (isHiddenUserText(text, isMeta)) return null
  return compactFormAnswer(text)
}

function beatTitle(beat: string): string {
  if (beat === 'intro') return '开工'
  if (beat === 'resume') return 'Resume'
  if (beat === 'dream') return 'Dream'
  return 'Wake'
}

function replyMsgType(kind: string, mime: string, name: string): string {
  const k = kind.toLowerCase()
  if (k === 'image') return 'image'
  if (k === 'video') return 'video'
  if (k === 'audio') return 'voice'
  if (k === 'file') return 'file'
  if (k === 'form') return 'text'
  if (k === 'text') return 'text'
  const m = mime.toLowerCase()
  if (m.startsWith('image/')) return 'image'
  if (m.startsWith('video/')) return 'video'
  if (m.startsWith('audio/')) return 'voice'
  const lower = name.toLowerCase()
  if (/\.(png|jpe?g|gif|webp|bmp|svg)$/.test(lower)) return 'image'
  if (/\.(mp4|webm|mov|mkv)$/.test(lower)) return 'video'
  if (/\.(mp3|wav|ogg|m4a|aac)$/.test(lower)) return 'voice'
  return 'file'
}

/** 追加一条：同 id 跳过；定稿用户条顶掉同文案的 ingress 预览。 */
export function appendBotImLive(
  prev: readonly BotImLiveMessage[],
  message: BotImLiveMessage,
): BotImLiveMessage[] {
  if (prev.some((row) => row.id === message.id)) return [...prev]
  let next = [...prev]
  if (message.role === 'user') {
    const text = String(message.text || '').trim()
    next = next.filter((row) => {
      if (!row.id.startsWith('ingress:')) return true
      return String(row.text || '').trim() !== text
    })
    // 只挡「列表末尾已经是这句」的重复预览。更早的同文案是上一轮，再发一次仍要落一条。
    const tail = next[next.length - 1]
    if (
      message.id.startsWith('ingress:') &&
      tail &&
      tail.role === 'user' &&
      String(tail.text || '').trim() === text
    ) {
      return [...prev]
    }
  }
  next.push(message)
  return next
}

/** 宿主信封 → 若命中 IM 规则则立刻推给订阅方。 */
export function applyBotImLiveEnvelope(raw: unknown): void {
  if (!raw || typeof raw !== 'object') return
  const msg = raw as Record<string, unknown>
  const sessionId = str(msg.sessionId)
  if (!sessionId) return
  const typ = str(msg.type)
  const data = rec(msg.data)
  const at = str(msg.ts) || str(msg.timestamp) || new Date().toISOString()

  if (typ === 'channel.ingress') {
    const text = str(data.text)
    if (!text) return
    const shown = normalizeUserImText(text)
    if (shown == null) return
    emit(sessionId, {
      id: `ingress:${sessionId}:${at}:${shown.slice(0, 80)}`,
      role: 'user',
      type: 'text',
      text: shown,
      at,
    })
    return
  }

  if (typ === 'channel.reply') {
    const kind = str(data.kind).toLowerCase()
    if (!['text', 'image', 'video', 'audio', 'file', 'form'].includes(kind)) return
    if (kind === 'text') {
      const text = str(data.text)
      if (!text) return
      emit(sessionId, {
        id: `reply-text:${sessionId}:${at}:${text.slice(0, 80)}`,
        role: 'assistant',
        type: 'text',
        text,
        at,
      })
      return
    }
    if (kind === 'form') {
      const callId = str(data.callId)
      const title = str(data.title) || '提问'
      if (!callId) return
      const questions = Array.isArray(data.questions) ? data.questions : []
      emit(sessionId, {
        id: `reply-form:${sessionId}:${callId}`,
        role: 'assistant',
        type: 'form',
        text: title,
        meta: { title, callId, questions, ...(data.answered === true ? { answered: true } : {}) },
        at,
      })
      return
    }
    const absPath = str(data.absPath)
    const path = absPath || str(data.path)
    if (!path) return
    const name = str(data.title) || str(data.name) || path
    const mime = str(data.mime)
    const msgType = replyMsgType(kind, mime, name)
    emit(sessionId, {
      id: `reply-media:${sessionId}:${kind}:${path}:${at}`,
      role: 'assistant',
      type: msgType,
      text: name,
      media: {
        path,
        name,
        mime,
        bytes: typeof data.size === 'number' ? data.size : undefined,
      },
      at,
    })
    return
  }

  // voice.utterance → 通话页签（voiceUtteranceLive），不进 IM。

  if (typ !== 'item.completed') return
  const row = rec(data.message)
  const msgType = str(data.itemKind) || str(row.type)
  const text = blocksText(row)
  const index = data.index
  const beat = str(data.beat)
  const scheduled = !!data.scheduledTrigger
  const isMeta = row.isMeta === true
  const itemAt = str(msg.timestamp) || str(data.createdAt) || at
  const indexKey = index == null ? itemAt : String(index)

  if (scheduled || beat || looksLikeWake(text)) {
    if (!text && !beat) return
    emit(sessionId, {
      id: `notice:${sessionId}:${indexKey}`,
      role: 'notice',
      type: 'notice',
      text,
      meta: { title: beatTitle(beat || (looksLikeWake(text) ? 'wake' : '')) },
      at: itemAt,
    })
    return
  }

  if (msgType === 'user' && text) {
    const shown = normalizeUserImText(text, isMeta)
    if (shown == null) return
    emit(sessionId, {
      id: `user:${sessionId}:${indexKey}`,
      role: 'user',
      type: 'text',
      text: shown,
      at: itemAt,
    })
  }

  // 助手 item.completed 正文不进 IM；对用户开口走 channel.reply
}
