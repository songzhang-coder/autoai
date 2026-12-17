/**
 * 本窗口打开文件 / 展开目录：开页签 + HTTP 校验 + 本窗投递（不经 plugin.call）。
 */
import { openPluginView } from './openPluginView'
import { deliverFilesNavigate } from './pendingFilesNavigate'
import { emitEvent } from './pluginEvents'

export async function openFileInThisWindow(
  path: string,
  line?: number,
  sessionId?: string,
): Promise<Record<string, unknown> | null> {
  let file = String(path || '')
    .trim()
    .replace(/\\/g, '/')
  if (file.startsWith('./')) file = file.slice(2)
  if (!file) return null
  openPluginView('files', 'editor')
  const opts = sessionId ? { sessionId } : undefined
  const result = await emitEvent(
    'file.open',
    line != null && Number.isFinite(line) && line > 0 ? { file, line } : { file },
    opts,
  )
  const outFile = String(result?.file || file).trim()
  if (!outFile) return result
  const outLine = Number(result?.line || 0)
  deliverFilesNavigate(
    outLine > 0 ? { kind: 'open', file: outFile, line: outLine } : { kind: 'open', file: outFile },
  )
  return result
}

export async function revealFolderInThisWindow(
  dir: string,
  sessionId?: string,
): Promise<Record<string, unknown> | null> {
  const raw = String(dir || '')
    .trim()
    .replace(/\\/g, '/')
  if (!raw) return null
  openPluginView('files', 'editor')
  const opts = sessionId ? { sessionId } : undefined
  const result = await emitEvent('folder.open', { dir: raw }, opts)
  const outDir = String(result?.dir || raw).trim()
  if (!outDir) return result
  deliverFilesNavigate({ kind: 'reveal', dir: outDir })
  return result
}
