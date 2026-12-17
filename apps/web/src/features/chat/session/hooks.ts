import { useCallback, useSyncExternalStore } from 'react'
import type { ChatSessionSnapshot } from './ChatSession'
import { chatSessions } from './chatSessions'

/** 订阅单个会话的快照；未订阅的会话返回空快照。 */
export function useChatSession(sessionId: string): ChatSessionSnapshot {
  const sid = sessionId.trim()
  const subscribe = useCallback((fn: () => void) => chatSessions.subscribe(sid, fn), [sid])
  const getSnapshot = useCallback(() => chatSessions.snapshot(sid), [sid])
  return useSyncExternalStore(subscribe, getSnapshot)
}
