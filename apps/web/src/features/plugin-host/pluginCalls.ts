/**
 * 插件调用与页签的绑定：动作声明了 view 时把调用阶段推给该 view。
 * 已打开的页签与悬浮面板订阅后展示；HostContext 仍只在打开时经 hello 下发。
 */
import { parseApiResponse } from '@/shared/api'
import { sessionApiUrl } from '@/shared/sessionApiUrl'

export type PluginCallPhase = 'start' | 'progress' | 'result'

export type PluginCallEvent = {
  callId: string
  toolUseId?: string
  plugin: string
  action: string
  view: string
  phase: PluginCallPhase
  input?: Record<string, unknown>
  chunk?: string
  output?: Record<string, unknown>
  error?: string
  /** 通道可过滤的工具类型；file 按文件交付。 */
  toolType?: 'file'
}

/** 一次调用的当前状态：服务端落库的 start/result 合并本页面收到的实时进度。 */
export type PluginCallRecord = {
  callId: string
  toolUseId?: string
  plugin: string
  action: string
  view: string
  status: 'running' | 'done' | 'error'
  toolType?: 'file'
  input?: Record<string, unknown>
  output?: Record<string, unknown>
  error?: string
  /** 本页面收到的进度输出（进度不落库，刷新后只剩 output）。 */
  progress?: string
  startedAt: string
  endedAt?: string
}

type Listener = (sessionId: string, ev: PluginCallEvent) => void

const listeners = new Set<Listener>()

/** 本页面收到的实时事件，按 会话+插件+view 分组；页签晚于调用挂载时据此补齐。 */
const liveLog = new Map<string, PluginCallEvent[]>()
const LIVE_LOG_LIMIT = 2000

function logKey(sessionId: string, plugin: string, view: string): string {
  return sessionId + '\n' + plugin + '\n' + view
}

function remember(sessionId: string, ev: PluginCallEvent): void {
  const key = logKey(sessionId, ev.plugin, ev.view)
  const list = liveLog.get(key) || []
  list.push(ev)
  if (list.length > LIVE_LOG_LIMIT) list.splice(0, list.length - LIVE_LOG_LIMIT)
  liveLog.set(key, list)
}

export function subscribePluginCalls(listener: Listener): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

/** 记录并转发事件给已挂载的页签 / 悬浮面板。 */
function publish(sessionId: string, ev: PluginCallEvent): void {
  remember(sessionId, ev)
  for (const fn of listeners) fn(sessionId, ev)
}

function str(value: unknown): string {
  return typeof value === 'string' ? value.trim() : ''
}

function record(value: unknown): Record<string, unknown> | undefined {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : undefined
}

/** 网关 plugin.call / plugin.call.progress 信封 → 转发给已挂载的页签内容。 */
export function applyPluginCallEnvelope(raw: unknown): void {
  const env = record(raw)
  if (!env) return
  const type = str(env.type)
  if (type !== 'plugin.call' && type !== 'plugin.call.progress') return
  const sessionId = str(env.sessionId)
  const data = record(env.data) || {}
  const phase = str(data.phase) as PluginCallPhase
  const ev: PluginCallEvent = {
    callId: str(data.callId),
    toolUseId: str(data.toolUseId) || undefined,
    plugin: str(data.plugin),
    action: str(data.action),
    view: str(data.view),
    phase,
    input: record(data.input),
    chunk: typeof data.chunk === 'string' ? data.chunk : undefined,
    output: record(data.output),
    error: str(data.error) || undefined,
    toolType: str(data.toolType) === 'file' ? 'file' : undefined,
  }
  if (!sessionId || !ev.callId || !ev.plugin || !ev.view) return
  if (phase !== 'start' && phase !== 'progress' && phase !== 'result') return
  publish(sessionId, ev)
}

/** 某 view 的全部调用：服务端落库记录叠加本页面实时事件（含进度），按开始顺序排列。 */
export async function listPluginCallsForView(
  sessionId: string,
  plugin: string,
  view: string,
): Promise<PluginCallRecord[]> {
  const res = await fetch(sessionApiUrl('/api/sessions/plugin-calls', sessionId, { plugin }), {
    credentials: 'include',
  })
  const body = await parseApiResponse<{ calls?: PluginCallRecord[] }>(res)
  const out = (Array.isArray(body?.calls) ? body.calls : []).filter((row) => row.view === view)
  const byId = new Map(out.map((row) => [row.callId, row]))
  for (const ev of liveLog.get(logKey(sessionId, plugin, view)) || []) {
    let row = byId.get(ev.callId)
    if (!row) {
      if (ev.phase !== 'start') continue
      row = {
        callId: ev.callId,
        toolUseId: ev.toolUseId,
        plugin: ev.plugin,
        action: ev.action,
        view: ev.view,
        status: 'running',
        input: ev.input,
        startedAt: new Date().toISOString(),
      }
      byId.set(ev.callId, row)
      out.push(row)
      continue
    }
    if (ev.phase === 'progress' && ev.chunk) row.progress = (row.progress || '') + ev.chunk
    if (ev.phase === 'result') {
      row.output = ev.output
      row.error = ev.error
      row.status = ev.error ? 'error' : 'done'
    }
  }
  return out
}
