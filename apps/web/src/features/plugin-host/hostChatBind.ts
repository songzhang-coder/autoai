/**
 * 宿主对会话的订阅：中间聊天列的主会话始终订阅；
 * 切走的会话若回合仍在跑则继续订阅，回到 idle 后释放，左栏运行态因此保持实时。
 * 插件页签里的执行详情（状态 / 长任务）用 pin 钉住，关页签再放。
 */

import { chatSessions } from '@/features/chat/session/chatSessions'
import { postNative } from './native'

const pinned = new Set<string>()

/** 订阅会话：建状态容器并向网关 listen。 */
export function openHostChatSession(sessionId: string): void {
  const sid = sessionId.trim()
  if (!sid) return
  chatSessions.ensure(sid)
  postNative({ type: 'listen', sessionId: sid })
}

/** 退订会话：释放状态容器并向网关 unlisten。 */
export function closeHostChatSession(sessionId: string): void {
  const sid = sessionId.trim()
  if (!sid) return
  chatSessions.drop(sid)
  postNative({ type: 'unlisten', sessionId: sid })
}

/** 钉住页签里的执行会话，idle 时也不释放；可同时钉多条。 */
export function pinHostChatSession(sessionId: string): void {
  const sid = sessionId.trim()
  if (!sid) return
  pinned.add(sid)
  openHostChatSession(sid)
}

/** 松开钉住的执行会话；回合已结束则退订。 */
export function unpinHostChatSession(sessionId: string): void {
  const sid = sessionId.trim()
  if (!sid || !pinned.has(sid)) return
  pinned.delete(sid)
  if (chatSessions.get(sid)?.isRunning()) return
  closeHostChatSession(sid)
}

/** 释放主会话与钉住会话以外、已回到 idle 的会话。 */
export function releaseIdleHostChatSessions(mainSessionId: string): void {
  const keep = mainSessionId.trim()
  for (const sid of chatSessions.ids()) {
    if (sid === keep || pinned.has(sid)) continue
    if (chatSessions.get(sid)?.isRunning()) continue
    closeHostChatSession(sid)
  }
}
