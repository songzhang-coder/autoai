/**
 * 会话文件变更详情：GET /api/sessions/code-changes?sessionId=
 */

import { httpOriginForApi, parseApiResponse } from '@/shared/api'

export type SessionCodeChangeFile = {
  path: string
  open: string
  code: 'A' | 'M' | 'D' | string
  additions: number
  deletions: number
  diff: string
  truncated?: boolean
  binary?: boolean
}

export type SessionCodeChangeReview = {
  sessionId: string
  files: SessionCodeChangeFile[]
  additions: number
  deletions: number
}

function nonNeg(v: unknown): number {
  const n = Number(v)
  if (!Number.isFinite(n) || n < 0) return 0
  return Math.floor(n)
}

/** 拉取会话文件变更详情（含 unified diff）。 */
export async function fetchSessionCodeChanges(
  sessionId: string,
  signal?: AbortSignal,
): Promise<SessionCodeChangeReview> {
  const sid = String(sessionId || '').trim()
  if (!sid) {
    return { sessionId: '', files: [], additions: 0, deletions: 0 }
  }
  const url = new URL('/api/sessions/code-changes', httpOriginForApi() + '/')
  url.searchParams.set('sessionId', sid)
  const res = await fetch(url.toString(), {
    method: 'GET',
    credentials: 'include',
    signal,
  })
  const body = await parseApiResponse<Record<string, unknown>>(res)
  const filesRaw = Array.isArray(body.files) ? body.files : []
  const files: SessionCodeChangeFile[] = []
  for (const item of filesRaw) {
    if (!item || typeof item !== 'object') continue
    const row = item as Record<string, unknown>
    const path = String(row.path || '').trim()
    if (!path) continue
    files.push({
      path,
      open: String(row.open || path).trim() || path,
      code: String(row.code || 'M').trim() || 'M',
      additions: nonNeg(row.additions),
      deletions: nonNeg(row.deletions),
      diff: String(row.diff || ''),
      truncated: !!row.truncated,
      binary: !!row.binary,
    })
  }
  return {
    sessionId: String(body.sessionId || sid).trim(),
    files,
    additions: nonNeg(body.additions),
    deletions: nonNeg(body.deletions),
  }
}
