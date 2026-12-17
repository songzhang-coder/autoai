/** Composer 粘贴/拖放附件：收集文件、规范化命名、拼发送文本。 */

import { formatWorkspaceAtMention } from './promptEditor'

export type ComposerAttachment = {
  id: string
  fileName: string
  mimeType: string
  /** 图片本地预览；非图片为 null */
  previewUrl: string | null
  /** 原文件，发送时上传 */
  file: File | null
  path: string | null
  /** pending=仅本地；uploading=上传中；ready=已有工作区路径；error=失败可重试 */
  status: 'pending' | 'uploading' | 'ready' | 'error'
  error?: string
}

export function isImageMime(mime: string): boolean {
  return mime.startsWith('image/')
}

export function newAttachmentId(): string {
  return 'att-' + Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 8)
}

/** 剪贴板/拖放里的无名截图补扩展名，并加时间戳避免同名覆盖。 */
export function composerFileName(file: File, source: 'paste' | 'drop' | 'pick'): string {
  const mime = file.type || 'application/octet-stream'
  let name = (file.name || '').trim()
  if (!name || name === 'blob' || name === 'image.png' || name === 'image.jpg') {
    const ext = extForMime(mime)
    const stamp = Date.now().toString(36)
    return (source === 'paste' ? 'paste-' : 'file-') + stamp + '.' + ext
  }
  if (source === 'paste') {
    const dot = name.lastIndexOf('.')
    const stamp = Date.now().toString(36)
    return dot > 0 ? name.slice(0, dot) + '-' + stamp + name.slice(dot) : name + '-' + stamp
  }
  return name
}

/** 尽量让 File.name 与上传名一致；失败时仍返回原 File，由 FormData 第三参带正确文件名。 */
export function normalizeComposerFile(file: File, source: 'paste' | 'drop' | 'pick'): File {
  const mime = file.type || 'application/octet-stream'
  const name = composerFileName(file, source)
  if (name === file.name && mime === (file.type || '')) return file
  try {
    const renamed = new File([file], name, { type: mime, lastModified: file.lastModified || Date.now() })
    if (renamed.name === name) return renamed
  } catch {
    // ignore
  }
  return file
}

function extForMime(mime: string): string {
  switch (mime) {
    case 'image/png':
      return 'png'
    case 'image/jpeg':
      return 'jpg'
    case 'image/gif':
      return 'gif'
    case 'image/webp':
      return 'webp'
    case 'image/svg+xml':
      return 'svg'
    case 'application/pdf':
      return 'pdf'
    default: {
      const sub = mime.split('/')[1]
      if (sub && /^[a-z0-9]+$/i.test(sub)) return sub
      return 'bin'
    }
  }
}

/** 从 DataTransfer 取文件列表（粘贴截图、Finder 拖入等）。 */
export function filesFromDataTransfer(data: DataTransfer | null | undefined): File[] {
  if (!data) return []
  // 粘贴时同一文件常同时出现在 files 与 items；items.getAsFile() 会生成新
  // lastModified，按字段去重拦不住。优先只用 FileList，没有再退回 items。
  if (data.files?.length) return Array.from(data.files)
  const out: File[] = []
  const seen = new Set<string>()
  if (!data.items?.length) return out
  for (let i = 0; i < data.items.length; i++) {
    const item = data.items[i]
    if (item.kind !== 'file') continue
    const file = item.getAsFile()
    if (!file) continue
    const key = file.type + ':' + file.size
    if (seen.has(key)) continue
    seen.add(key)
    out.push(file)
  }
  return out
}

export function composeSendText(draft: string, attachments: ComposerAttachment[]): string {
  const mentions = attachments
    .filter((a) => a.status === 'ready' && a.path)
    .map((a) => formatWorkspaceAtMention(a.path!))
  const body = draft.trim()
  if (!mentions.length) return body
  if (!body) return mentions.join(' ')
  return body + (/\s$/.test(draft) ? '' : ' ') + mentions.join(' ')
}

export function revokeAttachmentPreview(att: ComposerAttachment) {
  if (att.previewUrl) URL.revokeObjectURL(att.previewUrl)
}
