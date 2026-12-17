import { httpOriginForApi } from '@/shared/api'

/**
 * 会话级 HTTP URL：只带 sessionId，后端按会话解析归属。
 */
export function sessionApiUrl(
  path: string,
  sessionId: string,
  extra?: Record<string, string | undefined>,
): string {
  const u = new URL(path, httpOriginForApi() + '/')
  u.searchParams.set('sessionId', String(sessionId || '').trim())
  if (extra) {
    for (const [key, value] of Object.entries(extra)) {
      const v = value == null ? '' : String(value).trim()
      if (v) u.searchParams.set(key, v)
    }
  }
  return u.toString()
}
