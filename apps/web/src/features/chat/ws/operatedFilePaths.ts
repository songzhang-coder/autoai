/**
 * 本会话改动文件路径：权威来自服务端 session.snapshot.operatedFiles
 *（ACP edit/write/delete / content.diff，对齐 Cursor Review）。
 * 正文链化与圆环旁列表共用同一套索引。
 */

import {
  buildKnownPathIndex,
  type KnownPathIndex,
} from '../chatFileLink'

/** 规范化服务端下发的 operatedFiles 原文列表。 */
export function normalizeOperatedFilePaths(raw: unknown): string[] {
  if (!Array.isArray(raw)) return []
  const out: string[] = []
  const seen = new Set<string>()
  for (let i = 0; i < raw.length; i++) {
    const path = typeof raw[i] === 'string' ? String(raw[i]).trim() : ''
    if (!path || seen.has(path)) continue
    seen.add(path)
    out.push(path)
  }
  return out
}

/** 由服务端路径原文构建正文/列表共用的已知路径索引。 */
export function buildOperatedPathIndex(rawPaths: string[]): KnownPathIndex {
  return buildKnownPathIndex(rawPaths)
}

/** 变更路径归一去重后的打开用路径列表（绝对原样、相对保持；排序）。 */
export function listOperatedOpenPaths(rawPaths: string[]): string[] {
  const index = buildOperatedPathIndex(rawPaths)
  const seen = new Set<string>()
  const out: string[] = []
  for (const open of index.openByMatcher.values()) {
    if (!open || seen.has(open)) continue
    seen.add(open)
    out.push(open)
  }
  return out.sort((a, b) => a.localeCompare(b))
}
