/**
 * 登录回跳：未登录跳转时保留来源页，登录成功后安全恢复。
 */

/** 当前页的 pathname + search + hash（同源相对路径）。 */
function currentAppLocation(): string {
  return (
    window.location.pathname +
    window.location.search +
    window.location.hash
  )
}

/**
 * 校验回跳目标：仅允许同源相对路径，排除登录页与协议相对 URL。
 */
function isSafeAppReturnPath(raw: string): boolean {
  const path = String(raw || '').trim()
  if (!path.startsWith('/') || path.startsWith('//')) return false
  if (path.includes('://') || path.includes('\\')) return false
  try {
    const u = new URL(path, window.location.origin)
    if (u.origin !== window.location.origin) return false
    if (
      u.pathname === '/login' ||
      u.pathname.endsWith('/login.html')
    ) {
      return false
    }
    return true
  } catch {
    return false
  }
}

/**
 * 构建 /login URL。
 * - returnPath 省略：附带当前页
 * - returnPath 为 null：不附带回跳（如主动登出）
 */
function buildLoginUrl(returnPath?: string | null): string {
  const login = new URL('/login', window.location.origin)
  if (returnPath === null) return login.pathname
  const candidate =
    returnPath != null ? String(returnPath) : currentAppLocation()
  if (isSafeAppReturnPath(candidate)) {
    login.searchParams.set('redirect', candidate)
  }
  return login.pathname + login.search
}

/** 跳转到登录页，默认保留当前页为回跳目标。 */
export function redirectToLogin(opts?: { returnPath?: string | null }): void {
  window.location.replace(buildLoginUrl(opts?.returnPath))
}

/** 从登录页 query 读取并校验 redirect 参数。 */
export function readLoginRedirectParam(): string {
  try {
    const raw =
      new URLSearchParams(window.location.search).get('redirect') || ''
    return isSafeAppReturnPath(raw) ? raw : ''
  } catch {
    return ''
  }
}
