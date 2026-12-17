/**
 * 会话 env：读 /api/sessions/overrides，写 PATCH merge。
 */

import { httpOriginForApi, parseApiResponse } from '@/shared/api'

/**
 * 拉取回来的 env 垫底；本机已显式持有的键（含空串清值）优先。
 * 未在本机出现的键用服务端垫底，避免半残 local 把库里的值盖没。
 */
export function mergeFetchedSessionEnv(
  local: Record<string, string>,
  fetched: Record<string, string>,
): Record<string, string> {
  const out: Record<string, string> = { ...fetched }
  for (const key of Object.keys(local || {})) {
    out[key] = String(local[key] || '').trim()
  }
  return out
}

/**
 * 拉取会话 env 覆盖（含平台注入的插件设置键与 WS_WORKSPACE_DEVICE 默认）。
 * Host 在挂载依赖 env 的插件页之前调用，避免插件在空 env 下抢跑。
 */
export async function fetchSessionOverrideEnv(
  sessionId: string,
): Promise<Record<string, string>> {
  const sid = String(sessionId || '').trim()
  if (!sid) return {}
  const u = new URL('/api/sessions/overrides', httpOriginForApi() + '/')
  u.searchParams.set('sessionId', sid)
  const body = await parseApiResponse<{ env?: Record<string, string> }>(
    await fetch(u.toString(), { credentials: 'include', cache: 'no-store' }),
  )
  const env = body && typeof body === 'object' ? body.env : null
  if (!env || typeof env !== 'object') return {}
  const out: Record<string, string> = {}
  for (const [key, value] of Object.entries(env)) {
    out[String(key)] = String(value ?? '')
  }
  return out
}

/** 写入会话 env；caller 为写入的插件，用户在宿主界面的写入不带 caller。 */
export async function patchSessionEnv(
  sessionId: string,
  patch: Record<string, string>,
  caller?: string,
): Promise<void> {
  const sid = String(sessionId || '').trim()
  if (!sid) return
  const env = { ...patch }
  if (!Object.keys(env).length) return
  const u = new URL('/api/sessions/overrides', httpOriginForApi() + '/')
  u.searchParams.set('sessionId', sid)
  const body: Record<string, unknown> = { env }
  if (caller) body.caller = caller
  await parseApiResponse(
    await fetch(u.toString(), {
      method: 'PATCH',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify(body),
    }),
  )
}
