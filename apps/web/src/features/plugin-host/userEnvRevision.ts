/**
 * 用户级环境版本号：插件的用户级环境经宿主写入成功后自增，依赖它的会话字段据此重拉选项。
 */
import { useSyncExternalStore } from 'react'

const revisions = new Map<string, number>()
const listeners = new Set<() => void>()

/** 标记某插件的用户级环境已变更。 */
export function bumpUserEnv(plugin: string): void {
  const name = String(plugin || '').trim()
  if (!name) return
  revisions.set(name, (revisions.get(name) || 0) + 1)
  for (const listener of listeners) listener()
}

/** 读取某插件的用户级环境版本号。 */
export function userEnvRevision(plugin: string): number {
  return revisions.get(String(plugin || '').trim()) || 0
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

/** 订阅某插件的用户级环境版本号。 */
export function useUserEnvRevision(plugin: string): number {
  return useSyncExternalStore(subscribe, () => userEnvRevision(plugin))
}
