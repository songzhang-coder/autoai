/**
 * 会话分发：一条下行信封按 sessionId 交给对应 ChatSession。
 * 页面订阅自己关心的会话（时间线 / 回合状态），左栏订阅各会话运行态的变化。
 */

import {
  ChatSession,
  EMPTY_SESSION_SNAPSHOT,
  type ChatSessionSnapshot,
  type Envelope,
  type RenderScheduler,
} from './ChatSession'

function envelopeSessionId(raw: Envelope): string {
  const direct = typeof raw.sessionId === 'string' ? raw.sessionId.trim() : ''
  if (direct) return direct
  const data = raw.data
  if (data && typeof data === 'object') {
    const nested = (data as Record<string, unknown>).sessionId
    if (typeof nested === 'string') return nested.trim()
  }
  return ''
}

/** 会话回合运行态变化：每次 running ⇄ idle 各通知一次。 */
export type RunningListener = (sessionId: string, running: boolean) => void

/** 用户消息撤回成功：text 回填到该会话的输入框。 */
export type RecalledListener = (sessionId: string, text: string) => void

export class ChatSessionRegistry {
  private readonly sessions = new Map<string, ChatSession>()
  private readonly listeners = new Map<string, Set<() => void>>()
  private readonly runningListeners = new Set<RunningListener>()
  private readonly recalledListeners = new Set<RecalledListener>()
  private readonly running = new Map<string, boolean>()

  constructor(
    private readonly schedule: RenderScheduler,
    private readonly now: () => number = Date.now,
  ) {}

  /** 会话开始订阅：建立状态容器（已存在则保持）。 */
  ensure(sessionId: string): ChatSession {
    const sid = sessionId.trim()
    let session = this.sessions.get(sid)
    if (!session) {
      session = new ChatSession(sid, (s) => this.changed(s), this.schedule, this.now)
      this.sessions.set(sid, session)
    }
    return session
  }

  get(sessionId: string): ChatSession | undefined {
    return this.sessions.get(sessionId.trim())
  }

  ids(): string[] {
    return Array.from(this.sessions.keys())
  }

  /** 会话停止订阅：释放状态容器。 */
  drop(sessionId: string): void {
    const sid = sessionId.trim()
    const session = this.sessions.get(sid)
    if (!session) return
    session.dispose()
    this.sessions.delete(sid)
    this.running.delete(sid)
    this.notify(sid)
  }

  /** 下行信封分发；没有订阅该会话时丢弃。 */
  dispatch(raw: Envelope): void {
    const sid = envelopeSessionId(raw)
    if (!sid) return
    this.sessions.get(sid)?.apply(raw)
  }

  /** 连接断开：全部会话等待重新附着。 */
  detachAll(): void {
    for (const session of this.sessions.values()) session.detach()
  }

  subscribe(sessionId: string, fn: () => void): () => void {
    const sid = sessionId.trim()
    let set = this.listeners.get(sid)
    if (!set) {
      set = new Set()
      this.listeners.set(sid, set)
    }
    set.add(fn)
    return () => {
      set.delete(fn)
      if (!set.size) this.listeners.delete(sid)
    }
  }

  snapshot(sessionId: string): ChatSessionSnapshot {
    return this.sessions.get(sessionId.trim())?.getSnapshot() ?? EMPTY_SESSION_SNAPSHOT
  }

  subscribeRunning(fn: RunningListener): () => void {
    this.runningListeners.add(fn)
    return () => {
      this.runningListeners.delete(fn)
    }
  }

  /** 撤回会话最近一条用户输入，成功后通知订阅方回填输入框。 */
  async recall(sessionId: string): Promise<void> {
    const sid = sessionId.trim()
    const text = await this.sessions.get(sid)?.recall()
    if (text == null) return
    for (const fn of Array.from(this.recalledListeners)) fn(sid, text)
  }

  subscribeRecalled(fn: RecalledListener): () => void {
    this.recalledListeners.add(fn)
    return () => {
      this.recalledListeners.delete(fn)
    }
  }

  private changed(session: ChatSession): void {
    const sid = session.sessionId
    this.notify(sid)
    const running = session.isRunning()
    if ((this.running.get(sid) ?? false) === running) return
    this.running.set(sid, running)
    for (const fn of Array.from(this.runningListeners)) fn(sid, running)
  }

  private notify(sid: string): void {
    const set = this.listeners.get(sid)
    if (!set) return
    for (const fn of Array.from(set)) fn()
  }
}

export const chatSessions = new ChatSessionRegistry((fn) => {
  requestAnimationFrame(fn)
})
