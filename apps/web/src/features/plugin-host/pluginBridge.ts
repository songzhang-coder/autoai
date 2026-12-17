/**
 * 插件页的平台代发：白名单平台接口与平台 WebSocket 都由 Host 代发，插件页拿不到 Cookie 也不能直连平台。
 */
import type { MethodResult, StreamEvent } from '@auto-ai/plugin-sdk/protocol'
import { httpOriginForApi } from '@/shared/api'
import { withTerminal } from '@/features/plugins/contributionHost'
import { bumpUserEnv } from './userEnvRevision'

/** host.plugins：插件中心可代发的平台接口（规整后的 pathname）：商店、已装插件与安装 / 更新 / 卸载、插件图标、助手列表（设置项 x-widget=bot）、插件设置表单的用户级环境。 */
const PLUGIN_API_RULES: Array<{ methods: string[]; path: RegExp }> = [
  { methods: ['GET'], path: /^\/api\/plugins\/(store|installed|contributions)$/ },
  { methods: ['GET'], path: /^\/api\/plugins\/[^/]+\/icon$/ },
  { methods: ['POST'], path: /^\/api\/plugins\/[^/]+\/(install|update)$/ },
  { methods: ['DELETE'], path: /^\/api\/plugins\/(?!(store|installed|contributions)$)[^/]+$/ },
  { methods: ['GET'], path: /^\/api\/bots$/ },
  { methods: ['GET', 'PUT'], path: /^\/api\/user\/env\/[^/]+$/ },
  { methods: ['GET'], path: /^\/api\/runtime\/rc\/ice$/ },
]

/** 规整插件给的 path 并按白名单校验；不放行返回 null。 */
export function allowedPluginApiPath(method: string, rawPath: string): string | null {
  const m = String(method || 'GET').toUpperCase()
  const raw = String(rawPath || '')
  if (!raw.startsWith('/api/') || raw.includes('\\')) return null
  let u: URL
  try {
    u = new URL(raw, 'http://plugin-api.invalid')
  } catch {
    return null
  }
  if (u.origin !== 'http://plugin-api.invalid') return null
  const ok = PLUGIN_API_RULES.some((rule) => rule.methods.includes(m) && rule.path.test(u.pathname))
  return ok ? u.pathname + u.search : null
}

/** Host 以当前用户身份代发白名单接口；as=dataUrl 时把响应体转成 data URL（图标）。 */
export async function runPluginApi(req: {
  method?: string
  path: string
  body?: unknown
  as?: string
}): Promise<MethodResult<'platform.api'>> {
  const method = String(req.method || 'GET').toUpperCase()
  const path = allowedPluginApiPath(method, req.path)
  if (!path) throw new Error(`不允许的平台接口：${method} ${req.path}`)
  const init: RequestInit = { method, credentials: 'include', cache: 'no-store' }
  if (req.body !== undefined) {
    init.headers = { 'Content-Type': 'application/json' }
    init.body = JSON.stringify(req.body)
  }
  const res = await fetch(withTerminal(path), init)
  if (req.as === 'dataUrl') {
    if (!res.ok) return { status: res.status }
    const blob = await res.blob()
    const dataUrl = await new Promise<string>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(String(reader.result || ''))
      reader.onerror = () => reject(reader.error || new Error('读取失败'))
      reader.readAsDataURL(blob)
    })
    return { status: res.status, dataUrl }
  }
  const body = await res.json().catch(() => undefined)
  const envPut = method === 'PUT' && res.ok ? USER_ENV_PATH.exec(path.split('?')[0]) : null
  if (envPut) bumpUserEnv(decodeURIComponent(envPut[1]))
  return { status: res.status, body }
}

const USER_ENV_PATH = /^\/api\/user\/env\/([^/]+)$/

/**
 * 平台路径 → WebSocket URL。
 * 非 http(s) 的注入源（历史桌面自定义协议）先落到 `http://localhost` 再写成 `ws:`；
 * 普通 `http(s)://…` 直接改成 `ws` / `wss`。
 */
export function wsUrlForApi(path: string): string {
  const origin = httpOriginForApi()
  let base = origin
  try {
    const o = new URL(origin.includes('://') ? origin : `https://${origin}`)
    if (o.protocol !== 'http:' && o.protocol !== 'https:') {
      base = `http://${o.host || 'localhost'}`
    }
  } catch {
    base = 'http://localhost'
  }
  const u = new URL(path, base.endsWith('/') ? base : `${base}/`)
  u.protocol = u.protocol === 'https:' ? 'wss:' : 'ws:'
  return u.toString()
}

/** 每个插件 iframe 一份：Host 代开平台 WebSocket，事件经 postMessage 转给插件页。 */
export class PluginStreamRelay {
  private sockets = new Map<string, WebSocket>()
  /** 本 iframe 经桥创建的 PTY，只允许附着/关闭这些。 */
  readonly ownedPtys = new Set<string>()

  constructor(private emit: (ev: StreamEvent) => void) {}

  open(streamId: string, path: string): void {
    if (!streamId || this.sockets.has(streamId)) throw new Error('streamId 无效或重复')
    const ws = new WebSocket(wsUrlForApi(path))
    ws.binaryType = 'arraybuffer'
    this.sockets.set(streamId, ws)
    ws.onopen = () => this.emit({ streamId, event: 'open' })
    ws.onmessage = (ev) => this.emit({ streamId, event: 'message', data: ev.data as string | ArrayBuffer })
    ws.onerror = () => this.emit({ streamId, event: 'error' })
    ws.onclose = (ev) => {
      this.sockets.delete(streamId)
      this.emit({ streamId, event: 'close', code: ev.code, reason: ev.reason })
    }
  }

  send(streamId: string, data: unknown): void {
    const ws = this.sockets.get(streamId)
    if (!ws) throw new Error('流不存在：' + streamId)
    if (ws.readyState !== WebSocket.OPEN) throw new Error('流未打开：' + streamId)
    if (typeof data !== 'string' && !(data instanceof ArrayBuffer)) throw new Error('流数据须为字符串或 ArrayBuffer')
    ws.send(data)
  }

  close(streamId: string): void {
    const ws = this.sockets.get(streamId)
    if (!ws) return
    this.sockets.delete(streamId)
    try {
      ws.close()
    } catch {
      /* 已关闭 */
    }
  }

  /** iframe 卸载或页面离开：关闭流并删除本页创建的 PTY；keepalive 保证页面卸载时请求仍发出。 */
  dispose(): void {
    for (const id of [...this.sockets.keys()]) this.close(id)
    for (const ptyId of this.ownedPtys) {
      void fetch('/api/runtime/pty/' + encodeURIComponent(ptyId), { method: 'DELETE', credentials: 'include', keepalive: true }).catch(() => {})
    }
    this.ownedPtys.clear()
  }
}
