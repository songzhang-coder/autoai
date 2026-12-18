/**
 * 工作区宿主方法的实现：Host 注入 sessionId/cwd 后打 /api/workspace/cwd/*，插件不碰平台 URL。
 */
import type { MethodParams, MethodResult } from '@auto-ai/plugin-sdk/protocol'
import { httpOriginForApi, parseApiResponse } from '@/shared/api'
import { childDirNames, ROOT_DIR, type DirSource } from '@/shared/ui'

export type WorkspaceScope = {
  sessionId: string
  /** 工作区根下单段目录名（"." 为工作区根）；空串用会话 CWD。 */
  cwd: string
  /** 无会话时按工作环境列目录（插件页签不绑会话）。 */
  device?: string
}

const MEDIA_BLOB_MAX = 200 * 1024 * 1024

function cwdUrl(kind: string, scope: WorkspaceScope, extra: Record<string, string>): string {
  const sessionId = String(scope.sessionId || '').trim()
  const device = String(scope.device || '').trim()
  if (!sessionId && !device) throw new Error('会话未就绪')
  const u = new URL('/api/workspace/cwd/' + kind, httpOriginForApi() + '/')
  if (sessionId) u.searchParams.set('sessionId', sessionId)
  if (device) u.searchParams.set('device', device)
  if (scope.cwd) u.searchParams.set('cwd', scope.cwd)
  for (const [k, v] of Object.entries(extra)) {
    if (v) u.searchParams.set(k, v)
  }
  return u.toString()
}

/** 网关错误信封 {"error":true,"message":"…"} 的 message；没有时用 HTTP 状态码。 */
async function ensureOk(res: Response): Promise<Response> {
  if (res.ok) return res
  const body = (await res.json().catch(() => ({}))) as { message?: unknown }
  const message = typeof body?.message === 'string' ? body.message.trim() : ''
  throw new Error(message || 'HTTP ' + res.status)
}

function requirePath(path: unknown): string {
  const p = String(path ?? '').trim()
  if (!p) throw new Error('path 必填')
  return p
}

function mimeFromName(name: string): string {
  const ext = name.includes('.') ? name.slice(name.lastIndexOf('.') + 1).toLowerCase() : ''
  const map: Record<string, string> = {
    mp4: 'video/mp4',
    webm: 'video/webm',
    mov: 'video/quicktime',
    mkv: 'video/x-matroska',
    avi: 'video/x-msvideo',
    flv: 'video/x-flv',
    mp3: 'audio/mpeg',
    wav: 'audio/wav',
    flac: 'audio/flac',
    ogg: 'audio/ogg',
    m4a: 'audio/mp4',
    aac: 'audio/aac',
    png: 'image/png',
    jpg: 'image/jpeg',
    jpeg: 'image/jpeg',
    gif: 'image/gif',
    webp: 'image/webp',
    bmp: 'image/bmp',
    svg: 'image/svg+xml',
    ico: 'image/x-icon',
    avif: 'image/avif',
    pdf: 'application/pdf',
  }
  return map[ext] || ''
}

function decodeBase64(b64: string): Uint8Array<ArrayBuffer> {
  const bin = atob(b64)
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

export const workspaceOps = {
  async list(p: MethodParams<'workspace.list'>, scope: WorkspaceScope): Promise<MethodResult<'workspace.list'>> {
    const res = await fetch(cwdUrl('entries', scope, { path: String(p.path ?? '').trim() }), { credentials: 'include' })
    const body = (await parseApiResponse<{ entries?: MethodResult<'workspace.list'>['entries'] }>(await ensureOk(res))) || {}
    return { entries: Array.isArray(body.entries) ? body.entries : [] }
  },

  async read(p: MethodParams<'workspace.read'>, scope: WorkspaceScope): Promise<MethodResult<'workspace.read'>> {
    const res = await fetch(cwdUrl('file', scope, { path: requirePath(p.path) }), { credentials: 'include' })
    if (res.status === 404) throw new Error('文件不存在')
    return { content: await (await ensureOk(res)).text(), encoding: 'utf8' }
  },

  /** 读二进制：宿主带 Cookie 拉取后把 ArrayBuffer transfer 给插件页，页内 blob URL 预览或下载。 */
  async readBlob(p: MethodParams<'workspace.readBlob'>, scope: WorkspaceScope): Promise<MethodResult<'workspace.readBlob'>> {
    const path = requirePath(p.path)
    const res = await fetch(cwdUrl('file', scope, { path }), { credentials: 'include' })
    if (res.status === 404) throw new Error('文件不存在')
    await ensureOk(res)
    const len = Number(res.headers.get('content-length') || 0)
    if (Number.isFinite(len) && len > MEDIA_BLOB_MAX) throw new Error('文件过大，无法读取（上限 200MB）')
    const blob = await res.blob()
    if (blob.size > MEDIA_BLOB_MAX) throw new Error('文件过大，无法读取（上限 200MB）')
    const data = await blob.arrayBuffer()
    const name = path.split('/').pop() || path
    const mime = (blob.type || mimeFromName(name)).trim() || 'application/octet-stream'
    return { data, mime, name, bytes: data.byteLength }
  },

  async write(p: MethodParams<'workspace.write'>, scope: WorkspaceScope): Promise<MethodResult<'workspace.write'>> {
    const path = requirePath(p.path)
    const base64 = p.encoding === 'base64'
    await ensureOk(
      await fetch(cwdUrl('file', scope, { path }), {
        method: 'POST',
        credentials: 'include',
        headers: base64 ? undefined : { 'Content-Type': 'text/plain;charset=utf-8' },
        body: base64 ? new Blob([decodeBase64(String(p.content ?? ''))]) : String(p.content ?? ''),
      }),
    )
    return { path }
  },

  async mkdir(p: MethodParams<'workspace.mkdir'>, scope: WorkspaceScope): Promise<MethodResult<'workspace.mkdir'>> {
    const path = requirePath(p.path)
    await ensureOk(await fetch(cwdUrl('mkdir', scope, { path }), { method: 'POST', credentials: 'include' }))
    return { path }
  },

  /** recursive 为 true 时目录连同内容一起删；否则只能删空目录。 */
  async delete(p: MethodParams<'workspace.delete'>, scope: WorkspaceScope): Promise<MethodResult<'workspace.delete'>> {
    const path = requirePath(p.path)
    const url = cwdUrl('file', scope, { path, recursive: p.recursive === true ? '1' : '' })
    await ensureOk(await fetch(url, { method: 'DELETE', credentials: 'include' }))
    return { path }
  },

  async search(p: MethodParams<'workspace.search'>, scope: WorkspaceScope): Promise<MethodResult<'workspace.search'>> {
    const q = String(p.q ?? '').trim()
    if (!q) throw new Error('q 必填')
    const mode = String(p.mode ?? '').trim()
    const res = await fetch(
      cwdUrl('search', scope, { q, path: String(p.path ?? '').trim(), mode }),
      { credentials: 'include' },
    )
    const body = (await parseApiResponse<{ matches?: MethodResult<'workspace.search'>['matches'] }>(await ensureOk(res))) || {}
    return { matches: Array.isArray(body.matches) ? body.matches : [] }
  },
}

/** 目录选择对话框的数据源：路径一律相对工作区根（scope.cwd 取 "."）。 */
export function workspaceDirSource(scope: WorkspaceScope): DirSource {
  const root: WorkspaceScope = { ...scope, cwd: '.' }
  return {
    async children(dir) {
      const res = await workspaceOps.list({ path: dir === ROOT_DIR ? '' : dir }, root)
      return childDirNames(res.entries)
    },
    async mkdir(dir) {
      await workspaceOps.mkdir({ path: dir }, root)
    },
  }
}
