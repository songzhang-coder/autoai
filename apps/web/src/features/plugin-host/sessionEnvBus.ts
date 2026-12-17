/**
 * 会话级环境变量变更 EventBus（按 key 级别订阅）。
 *
 * 后端经 WS 推 session.env.changed envelope（仅变更的 key→新值），
 * applyHostEnvelope 转到本 bus 的 emit；Host 内置 widget 与插件 iframe
 * 按 (sessionId, key) 订阅，只收到自己关心的 key 变更（流量最小）。
 *
 * env 真相源在 session_overrides DB；本 bus 只做实时变更通知，不持有状态。
 */

type EnvChangeHandler = (value: string, patch: Record<string, string>) => void

type KeyHandlers = Map<string, Set<EnvChangeHandler>>
type SessionMap = Map<string, KeyHandlers>

const sessions: SessionMap = new Map()
const allHandlers = new Set<(sessionId: string, patch: Record<string, string>) => void>()

/** 订阅全部会话的全部 env 变更（宿主 bucket 用）；返回取消订阅函数。 */
export function subscribeAllSessionEnv(
  handler: (sessionId: string, patch: Record<string, string>) => void,
): () => void {
  allHandlers.add(handler)
  return () => {
    allHandlers.delete(handler)
  }
}

function ensureKeyHandlers(sessionId: string): KeyHandlers {
  let kh = sessions.get(sessionId)
  if (!kh) {
    kh = new Map()
    sessions.set(sessionId, kh)
  }
  return kh
}

function ensureHandlers(keyHandlers: KeyHandlers, key: string): Set<EnvChangeHandler> {
  let handlers = keyHandlers.get(key)
  if (!handlers) {
    handlers = new Set()
    keyHandlers.set(key, handlers)
  }
  return handlers
}

/**
 * 订阅指定会话的某个 env key 变更。
 * 返回取消订阅函数。
 */
export function subscribeSessionEnv(
  sessionId: string,
  key: string,
  handler: EnvChangeHandler,
): () => void {
  const sid = String(sessionId || '').trim()
  const k = String(key || '').trim()
  if (!sid || !k || !handler) return () => {}
  const keyHandlers = ensureKeyHandlers(sid)
  const handlers = ensureHandlers(keyHandlers, k)
  handlers.add(handler)
  return () => {
    handlers.delete(handler)
    if (handlers.size === 0) keyHandlers.delete(k)
    if (keyHandlers.size === 0) sessions.delete(sid)
  }
}

/**
 * 广播某会话的 env 变更（按 key 级别，仅通知订阅了对应 key 的 handler）。
 * patch 为本次变更的 key→新值（空串表示清空）。
 */
export function emitSessionEnvChanged(sessionId: string, patch: Record<string, string>): void {
  const sid = String(sessionId || '').trim()
  if (!sid || !patch) return
  for (const handler of allHandlers) {
    try {
      handler(sid, patch)
    } catch (err) {
      console.error('[sessionEnvBus] handler failed', sid, err)
    }
  }
  const keyHandlers = sessions.get(sid)
  if (!keyHandlers || keyHandlers.size === 0) return
  for (const [key, value] of Object.entries(patch)) {
    const handlers = keyHandlers.get(key)
    if (!handlers || handlers.size === 0) continue
    for (const handler of handlers) {
      try {
        handler(String(value || ''), patch)
      } catch (err) {
        // 单个 handler 异常不影响其他订阅者
        console.error('[sessionEnvBus] handler failed', sid, key, err)
      }
    }
  }
}
