/**
 * 工作台当前会话与 URL hash 同步：`/#s/<sessionId>`。
 * 刷新 / 分享链接时按 hash 回到同一会话；草稿态清掉 hash。
 */

const HASH_PREFIX = '#s/'

function trim(value: unknown): string {
  return String(value || '').trim()
}

/** 从 location.hash 读出会话 id（仅认 `#s/<id>`）。 */
export function readWorkSessionIdFromHash(hash = window.location.hash): string {
  const raw = String(hash || '')
  if (!raw.startsWith(HASH_PREFIX)) return ''
  try {
    return trim(decodeURIComponent(raw.slice(HASH_PREFIX.length)))
  } catch {
    return trim(raw.slice(HASH_PREFIX.length))
  }
}

/** 拼会话 hash；空 sid 表示草稿（无 hash）。 */
export function workSessionHash(sessionId: string): string {
  const sid = trim(sessionId)
  if (!sid) return ''
  return HASH_PREFIX + encodeURIComponent(sid)
}

/**
 * 把当前主会话写进 URL hash（replaceState，不进历史栈）。
 * 草稿：去掉 hash，保留 pathname + search。
 */
export function syncWorkSessionHash(sessionId: string): void {
  if (typeof window === 'undefined') return
  const nextHash = workSessionHash(sessionId)
  const cur = String(window.location.hash || '')
  if (cur === nextHash) return
  if (!nextHash && !cur) return
  const next = window.location.pathname + window.location.search + nextHash
  window.history.replaceState(null, '', next)
}
