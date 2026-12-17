import type { HostContext } from '@auto-ai/plugin-sdk/protocol'

/** 插件页可见 env 的增量：值为空串表示该键被清除。 */
export function envChangedPatch(
  prev: Record<string, string>,
  next: Record<string, string>,
): Record<string, string> {
  const patch: Record<string, string> = {}
  const keys = new Set([...Object.keys(prev), ...Object.keys(next)])
  for (const key of keys) {
    const before = String(prev[key] ?? '')
    const after = String(next[key] ?? '')
    if (before !== after) patch[key] = after
  }
  return patch
}

/** 宿主下推给插件页的一条消息。 */
export type ContextPush =
  | { event: 'context'; data: HostContext }
  | { event: 'env.changed'; data: { env: Record<string, string> } }

export type ContextSync = {
  /** 合并后的上下文，作为下一次比较的基线。 */
  context: HostContext
  /** 本次要下推的消息；为空表示上下文没变。 */
  pushes: ContextPush[]
}

/**
 * 宿主上下文变化要下推的消息：
 * - 切会话推整份 context（sessionId 与随会话变化的 env 一起给到），插件按自身机制决定刷新哪些数据；
 * - 同会话内 env 变更推 env.changed 增量，页签激活态变更推 context。
 */
export function contextSync(frozen: HostContext, next: HostContext): ContextSync {
  if (frozen.sessionId !== next.sessionId) {
    return { context: next, pushes: [{ event: 'context', data: next }] }
  }
  const pushes: ContextPush[] = []
  let context = frozen
  const patch = envChangedPatch(frozen.env, next.env)
  if (Object.keys(patch).length) {
    context = { ...context, env: next.env }
    pushes.push({ event: 'env.changed', data: { env: patch } })
  }
  if (frozen.visible !== next.visible) {
    context = { ...context, visible: next.visible }
    pushes.push({ event: 'context', data: context })
  }
  return { context, pushes }
}
