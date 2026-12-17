/**
 * 本窗口把「打开文件 / 展开目录」投递给 files 页签：不经会话 plugin.call。
 * 页签未挂载时写入 pending；已挂载时通知订阅者立刻 postMessage。
 */

export type FilesNavigate =
  | { kind: 'open'; file: string; line?: number }
  | { kind: 'reveal'; dir: string }

let pending: FilesNavigate | null = null
const listeners = new Set<(nav: FilesNavigate) => void>()

/** 本窗口投递一次导航；保留 pending 供晚挂载的页签 take。 */
export function deliverFilesNavigate(nav: FilesNavigate): void {
  pending = nav
  for (const fn of listeners) fn(nav)
}

/** 页签挂载时取走本窗待处理导航（只服务 files/editor）。 */
export function takeFilesNavigate(): FilesNavigate | null {
  const out = pending
  pending = null
  return out
}

/** PluginEmbedHost 订阅后推给已挂载的 files iframe。 */
export function subscribeFilesNavigate(fn: (nav: FilesNavigate) => void): () => void {
  listeners.add(fn)
  return () => {
    listeners.delete(fn)
  }
}
