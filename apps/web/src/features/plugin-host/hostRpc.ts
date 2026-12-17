/**
 * 宿主 RPC 注册表：插件页的每个请求按方法表找 handler，先按内核 grants 判定能力再执行。
 * 方法、能力与类型来自 @auto-ai/plugin-sdk/protocol；HostHandlers 要求每个方法都有 handler。
 */
import {
  PROTOCOL_VERSION,
  isHostMethod,
  isRpcRequest,
  methodAllowed,
  type HostContext,
  type HostEvent,
  type HostEvents,
  type HostMethod,
  type MethodParams,
  type MethodResult,
  type RpcResponse,
  type ToastLevel,
} from '@auto-ai/plugin-sdk/protocol'
import type { PluginStreamRelay } from './pluginBridge'

/** 一个插件 iframe 的宿主侧会话：handler 只经它读上下文、改宿主 UI、推事件。 */
export type HostSession = {
  plugin: string
  /** 接收插件调用的 view：页签为自身 view id，悬浮面板为其声明的 view（未声明为空串）。 */
  view: string
  tabKey: string
  grants(): string[]
  sessionId(): string
  /** 会话全量 env（handler 用来取 WS_WORKSPACE_DEVICE、CWD 等）。 */
  sessionEnv(): Record<string, string>
  /** 下发给插件页的上下文（env 已按可见性过滤）。 */
  context(): HostContext
  relay: PluginStreamRelay
  toast(message: string, level: ToastLevel): void
  resize(height: number): void
  patchEnv(patch: Record<string, string>): Promise<void>
  push<E extends HostEvent>(event: E, data: HostEvents[E]): void
}

export type HostHandler<M extends HostMethod> = (
  params: MethodParams<M>,
  session: HostSession,
) => MethodResult<M> | Promise<MethodResult<M>>

export type HostHandlers = { [M in HostMethod]: HostHandler<M> }

/** handler 抛出它即按原文回给插件页。 */
export class HostRpcError extends Error {
  constructor(
    message: string,
    readonly code?: string,
  ) {
    super(message)
    this.name = 'HostRpcError'
  }
}

/** 从 RPC 结果里收集 ArrayBuffer，供 postMessage transfer 零拷贝。 */
export function collectTransferables(value: unknown, out: Transferable[] = []): Transferable[] {
  if (value instanceof ArrayBuffer) {
    out.push(value)
    return out
  }
  if (ArrayBuffer.isView(value) && value.buffer instanceof ArrayBuffer) {
    out.push(value.buffer)
    return out
  }
  if (Array.isArray(value)) {
    for (const item of value) collectTransferables(item, out)
    return out
  }
  if (value && typeof value === 'object') {
    for (const item of Object.values(value as Record<string, unknown>)) collectTransferables(item, out)
  }
  return out
}

/**
 * 处理一条插件页消息：不是 v3 请求返回 false；带 id 的请求必有一个响应，通知只执行不回包。
 * handler 的异常转成 error 响应，不会抛到宿主。
 */
export function serveHostRequest(
  raw: unknown,
  session: HostSession,
  reply: (res: RpcResponse, transfer?: Transferable[]) => void,
  handlers: HostHandlers,
): boolean {
  if (!isRpcRequest(raw)) return false
  const id = typeof raw.id === 'string' && raw.id ? raw.id : ''
  const respond = (res: { result?: unknown; error?: { message: string; code?: string } }) => {
    if (!id) return
    const msg = { v: PROTOCOL_VERSION, id, ...res } satisfies RpcResponse
    reply(msg, res.result !== undefined ? collectTransferables(res.result) : undefined)
  }
  const method = raw.method
  if (!isHostMethod(method)) {
    respond({ error: { message: `未知宿主方法：${method}`, code: 'unknown_method' } })
    return true
  }
  if (!methodAllowed(method, session.grants())) {
    respond({ error: { message: `插件 ${session.plugin} 未获授权调用 ${method}`, code: 'forbidden' } })
    return true
  }
  const params = raw.params && typeof raw.params === 'object' ? raw.params : {}
  const handler = handlers[method] as HostHandler<HostMethod>
  Promise.resolve()
    .then(() => handler(params as MethodParams<HostMethod>, session))
    .then(
      (result) => respond({ result: result ?? null }),
      (err: unknown) => {
        const message = err instanceof Error ? err.message : String(err)
        const code = err instanceof HostRpcError ? err.code : undefined
        respond({ error: { message: message || `${method} 失败`, ...(code ? { code } : {}) } })
      },
    )
  return true
}
