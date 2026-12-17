/**
 * HTTP API 客户端：统一处理 Cookie 凭证、REST {ok,data} 信封解包，以及 401 跳转登录。
 * 行为对齐 shared/wsAuth 的 API 解析约定。
 */

import { redirectToLogin } from './loginRedirect'

declare global {
  interface Window {
    __wsAuthFetchPatched?: boolean
    __AUTOAI_API_ORIGIN__?: string
  }
}

/** 解析 HTTP API 根地址：注入的 `__AUTOAI_API_ORIGIN__`、query `apiBase`，否则当前页 origin。 */
export function httpOriginForApi(): string {
  const injected = window.__AUTOAI_API_ORIGIN__
  if (injected && String(injected).trim()) {
    return String(injected).trim().replace(/\/+$/, '')
  }
  try {
    const fromQuery = new URLSearchParams(window.location.search).get('apiBase')
    if (fromQuery && String(fromQuery).trim()) {
      return String(fromQuery).trim().replace(/\/+$/, '')
    }
  } catch {
    /* 无 query 时走当前页 origin */
  }
  return window.location.origin.replace(/\/+$/, '')
}

/** 把指向当前页的 /api 请求改写到 API 源（同源或注入的 `__AUTOAI_API_ORIGIN__`）。 */
function rewriteApiFetchInput(input: RequestInfo | URL): {
  input: RequestInfo | URL
  url: string
} {
  const raw =
    typeof input === 'string'
      ? input
      : input instanceof URL
        ? input.href
        : input.url
  const origin = httpOriginForApi()
  try {
    const u = new URL(raw, window.location.href)
    if (!u.pathname.startsWith('/api/') || u.origin === origin) {
      return { input, url: u.toString() }
    }
    const rewritten = origin + u.pathname + u.search + u.hash
    if (typeof input === 'string' || input instanceof URL) {
      return { input: rewritten, url: rewritten }
    }
    return { input: new Request(rewritten, input), url: rewritten }
  } catch {
    return { input, url: raw }
  }
}

/** 将相对 API 路径拼成绝对 URL。 */
export function apiUrl(path: string): string {
  return new URL(path, httpOriginForApi() + '/').toString()
}

/** 判断目标 URL 是否属于本站 /api/*。 */
function isApiUrl(url: string): boolean {
  try {
    const u = new URL(url, httpOriginForApi() + '/')
    return u.pathname.startsWith('/api/')
  } catch {
    return false
  }
}

/**
 * 给 fetch 打补丁：对 /api/* 强制 credentials:include；
 * 非公开页收到 401（含登录过期）时进入登录：
 * Host 已挂载则走 autoaiNeedLogin（网页跳 /login，桌面进页内登录），否则直接跳 /login。
 * 首页 `/` 保持可浏览，不因匿名接口 401 被带走。
 */
export function installFetchCredentials(): void {
  if (window.__wsAuthFetchPatched) return
  window.__wsAuthFetchPatched = true
  const orig = window.fetch.bind(window)
  window.fetch = (async function (
    input: RequestInfo | URL,
    init?: RequestInit,
  ): Promise<Response> {
    const rewritten = rewriteApiFetchInput(input)
    const url = rewritten.url
    const nextInit: RequestInit = init ? { ...init } : {}
    if (isApiUrl(url)) {
      nextInit.credentials = 'include'
    }
    const res = await orig(rewritten.input, nextInit)
    if (
      res.status === 401 &&
      isApiUrl(url) &&
      !url.includes('/api/auth/login') &&
      !url.includes('/api/auth/sso/') &&
      !url.includes('/api/auth/google/') &&
      !url.includes('/api/auth/providers') &&
      !url.includes('/api/auth/me') &&
      !url.includes('/api/plugins/store')
    ) {
      const path = window.location.pathname
      const publicPage =
        path === '/' ||
        path === '/login' ||
        path.endsWith('/login.html')
      if (!publicPage) {
        const needLogin = window.autoaiNeedLogin
        if (typeof needLogin === 'function') {
          needLogin(true)
        } else {
          redirectToLogin()
        }
      }
    }
    return res
  }) as typeof fetch
}

type ApiEnvelope = {
  ok?: boolean
  error?: boolean
  message?: string
  data?: unknown
  total?: number
  page?: number
  pageSize?: number
}

/** 解析 REST 信封：error:true 或非 2xx 时抛错，否则返回原始 JSON body。 */
export async function parseApiEnvelope(res: Response): Promise<ApiEnvelope> {
  const body = (await res.json().catch(() => ({}))) as ApiEnvelope
  if (body && body.error === true) {
    throw new Error(body.message || res.statusText || 'request failed')
  }
  if (!res.ok) {
    throw new Error(body?.message || res.statusText || 'request failed')
  }
  return body
}

/** 取出信封中的 data 字段；无 data 时返回整个 body。 */
export async function parseApiResponse<T = unknown>(res: Response): Promise<T> {
  const body = await parseApiEnvelope(res)
  return (body.data !== undefined ? body.data : body) as T
}

/** 解析列表类响应，附带分页字段。 */
export async function parseApiList<T = unknown>(
  res: Response,
): Promise<{ items: T[]; total?: number; page?: number; pageSize?: number }> {
  const body = await parseApiEnvelope(res)
  return {
    items: Array.isArray(body.data) ? (body.data as T[]) : [],
    total: body.total,
    page: body.page,
    pageSize: body.pageSize,
  }
}
