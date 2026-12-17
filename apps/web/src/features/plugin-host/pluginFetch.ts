/**
 * 插件动作执行（plugin.action / plugin.action.result）：
 * 服务端跑 manifest runtime.actions 声明的动作，回传动作信封里的 result。
 * 请求帧经 sendGatewayFrame 投递；结果由浏览器 WS 或桌面原生层回推 window.autoaiPluginActionResult。
 */
import { contributionsBot, contributionsTerminal } from '@/features/plugins/contributionHost'
import { sendGatewayFrame } from './gatewayFrame'

type PendingAction = {
  resolve: (body: unknown) => void
  reject: (err: Error) => void
  timer: ReturnType<typeof setTimeout>
  onProgress?: (chunk: string) => void
}

type PluginActionPayload = {
  requestId: string
  sessionId?: string
  botId?: string
  /** 无会话调用时动作执行的终端；有会话时由会话绑定的终端决定。 */
  terminal?: string
  /** 发起调用的插件页；用户或平台直接发起时为空。 */
  caller?: string
  plugin: string
  action: string
  input?: Record<string, unknown>
}

type PluginActionResultMsg = {
  requestId?: string
  ok?: boolean
  data?: unknown
  error?: string
}

const pendingScripts = new Map<string, PendingAction>()
// 服务端按 manifest timeoutMs 强制超时并总会回包；这里只兜底回包丢失，不能短于声明超时。
const ACTION_TIMEOUT_MS = 10 * 60_000

/** 承载 plugin.action 的 WS 断开时立即失败所有在途动作：旧连接上的回包不会再到达。 */
export function rejectPendingPluginActions(reason: string): void {
  for (const [requestId, pending] of pendingScripts) {
    pendingScripts.delete(requestId)
    clearTimeout(pending.timer)
    pending.reject(new Error(reason))
  }
}

/** 收到 plugin.action.progress 后把 stderr 进度交给对应动作。 */
export function dispatchPluginActionProgress(msg: { requestId?: string; chunk?: string }): void {
  const requestId = String(msg.requestId || '').trim()
  const chunk = typeof msg.chunk === 'string' ? msg.chunk : ''
  if (!requestId || !chunk) return
  pendingScripts.get(requestId)?.onProgress?.(chunk)
}

/** 收到 plugin.action.result 后按 requestId 唤醒等待中的 Promise（直接回传 data）。 */
export function dispatchPluginActionResult(msg: PluginActionResultMsg): void {
  const requestId = String(msg.requestId || '').trim()
  if (!requestId) return
  const pending = pendingScripts.get(requestId)
  if (!pending) return
  pendingScripts.delete(requestId)
  clearTimeout(pending.timer)
  if (msg.ok === false || msg.error) {
    pending.reject(new Error(String(msg.error || '动作执行失败').trim() || '动作执行失败'))
    return
  }
  pending.resolve(msg.data ?? null)
}

/** 经主 /ws 连接发起 plugin.action，等响应回包（data 为动作信封里的 result）。 */
export function runPluginAction(params: {
  sessionId?: string
  caller?: string
  plugin: string
  action: string
  input?: Record<string, unknown>
  onProgress?: (chunk: string) => void
  /** 设置弹窗里的调用带上那个助手；缺省用当前聊天的助手。 */
  botId?: string
  terminal?: string
}): Promise<unknown> {
  const requestId =
    typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
      ? crypto.randomUUID()
      : 'pa-' + Math.random().toString(36).slice(2) + Date.now().toString(36)
  return new Promise<unknown>((resolve, reject) => {
    const timer = setTimeout(() => {
      pendingScripts.delete(requestId)
      reject(new Error('插件动作执行超时'))
    }, ACTION_TIMEOUT_MS)
    pendingScripts.set(requestId, { resolve, reject, timer, onProgress: params.onProgress })
    try {
      const payload: PluginActionPayload = {
        requestId,
        sessionId: params.sessionId,
        botId: String(params.botId || '').trim() || contributionsBot() || undefined,
        terminal: params.sessionId
          ? undefined
          : String(params.terminal || '').trim() || contributionsTerminal(),
        caller: params.caller,
        plugin: params.plugin,
        action: params.action,
        input: params.input,
      }
      sendGatewayFrame({ type: 'plugin.action', ...payload })
    } catch (err) {
      pendingScripts.delete(requestId)
      clearTimeout(timer)
      reject(err instanceof Error ? err : new Error(String(err)))
    }
  })
}

/** 桌面原生层收到 plugin.action.result 后回调此全局。 */
if (typeof window !== 'undefined') {
  ;(window as Window & { autoaiPluginActionResult?: (msg: PluginActionResultMsg) => void }).autoaiPluginActionResult =
    dispatchPluginActionResult
}
