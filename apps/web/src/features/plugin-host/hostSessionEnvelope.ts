/**
 * 会话信封 → 宿主会话状态。
 *
 * session.snapshot / session.ready 是网关的「厚附着包」：除时间线与运行态外，
 * 还带回该会话的 session_overrides.env 与 LLM 自动标题。宿主底栏字段、
 * 会话标题、左栏列表都靠这里解析出来的字段回填。
 *
 * 本模块不依赖传输层，也不依赖时间线 reducer：投影是纯函数，落状态走注入的 hooks，
 * 因此两条传输（网页 webHostRuntime / 桌面 Rust→autoaiChatEnvelope）能复用同一套规则。
 */

import { notifySessionListChanged } from '@/shared/sessionListEvents'

function trim(value: unknown): string {
  return String(value ?? '').trim()
}

function asRecord(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' ? (value as Record<string, unknown>) : {}
}

/** 会话信封携带的宿主会话状态。 */
type HostSessionEnvelopeState = {
  sessionId: string
  /** 需要回填 Host 底栏字段的会话 env；null 表示这封信封没带 env。 */
  env: Record<string, string> | null
  /** LLM 自动生成标题；空串表示这封信封没带标题。 */
  aiTitle: string
}

/**
 * 从信封里投影出会话级宿主状态。只认 session.snapshot / session.ready；其余返回 null。
 */
export function sessionEnvelopeState(raw: unknown): HostSessionEnvelopeState | null {
  const envelope = asRecord(raw)
  const type = trim(envelope.type)
  if (type !== 'session.snapshot' && type !== 'session.ready') return null
  const payload = asRecord(envelope.data)
  const sessionId = trim(envelope.sessionId) || trim(payload.sessionId)
  if (!sessionId) return null
  return {
    sessionId,
    env: sessionEnvOf(payload),
    aiTitle: type === 'session.snapshot' ? trim(payload.aiTitle ?? payload.title) : '',
  }
}

/** 会话 env 原样转字符串（空串表示清值，交由 mergeFetchedSessionEnv 与本地值合并）。 */
function sessionEnvOf(payload: Record<string, unknown>): Record<string, string> | null {
  const rawEnv = payload.env
  if (!rawEnv || typeof rawEnv !== 'object') return null
  const env: Record<string, string> = {}
  for (const [key, value] of Object.entries(rawEnv as Record<string, unknown>)) {
    env[String(key)] = String(value ?? '')
  }
  return env
}

/** 落状态的外部依赖：默认打到宿主注册的 window 钩子，测试可注入替身。 */
export type HostSessionHooks = {
  /** 会话 env 回填 Host 底栏字段（merge 语义由宿主侧决定）。 */
  attachEnv: (payload: { sessionId: string; env: Record<string, string> }) => void
  /** LLM 自动标题回填左栏列表项。 */
  setTitle: (sessionId: string, title: string) => void
  /** 会话集合可能变化（新会话首次被附着）时通知左栏刷新。 */
  notifyListChanged: () => void
}

function defaultHooks(): HostSessionHooks {
  return {
    attachEnv: (payload) => window.autoaiSessionMetaAttach?.(payload),
    setTitle: (sessionId, title) => window.autoaiSessionTitle?.(sessionId, title),
    notifyListChanged: notifySessionListChanged,
  }
}

/** 宿主见过的会话集合：首次见到某会话时刷新左栏，避免列表一直等不到新会话。 */
const seenSessionIds = new Set<string>()

/**
 * 把一条会话信封落成宿主会话状态。非会话信封是空操作。
 */
export function applySessionEnvelopeState(
  raw: unknown,
  hooks: HostSessionHooks = defaultHooks(),
  seen: Set<string> = seenSessionIds,
): void {
  const state = sessionEnvelopeState(raw)
  if (!state) return
  if (!seen.has(state.sessionId)) {
    seen.add(state.sessionId)
    hooks.notifyListChanged()
  }
  if (state.env) hooks.attachEnv({ sessionId: state.sessionId, env: state.env })
  if (state.aiTitle) hooks.setTitle(state.sessionId, state.aiTitle)
}
