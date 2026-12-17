/**
 * 用户消息里的 @workspace 附件：拆成正文和可预览的文件。
 * 发送时 composeSendText 把上传结果写成 @workspace/相对路径 或 @"workspace/带空格路径"。
 */

export type WorkspaceMentionKind = 'image' | 'video' | 'audio' | 'file'

export type WorkspaceMention = {
  /** 工作区根相对路径 */
  path: string
  name: string
  kind: WorkspaceMentionKind
}

export type MentionPart =
  | { kind: 'text'; text: string }
  | { kind: 'file'; file: WorkspaceMention }

const IMAGE_EXT = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'svg'])
const VIDEO_EXT = new Set(['mp4', 'webm', 'mov', 'mkv'])
const AUDIO_EXT = new Set(['mp3', 'wav', 'ogg', 'm4a', 'aac'])

/** 句尾标点留在正文里，不进文件路径。 */
const TRAIL_RE = /[.,;:!?，。、；：！？)）\]>」』]+$/u

export function fileBaseName(raw: string): string {
  const name = String(raw || '')
    .trim()
    .replace(/\\/g, '/')
  const base = name.split('/').filter(Boolean).pop() || ''
  return base || name || '文件'
}

export function workspaceMentionKind(path: string): WorkspaceMentionKind {
  const base = fileBaseName(path).toLowerCase()
  const dot = base.lastIndexOf('.')
  const ext = dot >= 0 ? base.slice(dot + 1) : ''
  if (IMAGE_EXT.has(ext)) return 'image'
  if (VIDEO_EXT.has(ext)) return 'video'
  if (AUDIO_EXT.has(ext)) return 'audio'
  return 'file'
}

function cleanRel(raw: string): string | null {
  let rel = String(raw || '')
    .trim()
    .replace(/\\/g, '/')
    .replace(/^\/+/, '')
  if (!rel || rel === '.' || rel.includes('\0')) return null
  if (rel === '..' || rel.startsWith('../') || rel.includes('/../')) return null
  return rel
}

/** 把用户正文拆成文字段和 @workspace 附件。没有附件时整段仍是一段文字。 */
export function splitWorkspaceMentions(text: string): MentionPart[] {
  const src = String(text || '')
  if (!src) return []
  const re = /@"workspace\/([^"]+)"|@workspace\/([^\s]+)/g
  const parts: MentionPart[] = []
  let last = 0
  let match: RegExpExecArray | null
  while ((match = re.exec(src))) {
    const quoted = match[1] != null
    const captured = quoted ? match[1] : match[2] || ''
    let path = captured
    let end = match.index + match[0].length
    if (!quoted) {
      const stripped = captured.replace(TRAIL_RE, '')
      path = stripped
      end = match.index + '@workspace/'.length + stripped.length
    }
    const rel = cleanRel(path)
    if (!rel) continue
    if (match.index > last) parts.push({ kind: 'text', text: src.slice(last, match.index) })
    parts.push({
      kind: 'file',
      file: { path: rel, name: fileBaseName(rel), kind: workspaceMentionKind(rel) },
    })
    last = end
  }
  if (last < src.length) parts.push({ kind: 'text', text: src.slice(last) })
  if (!parts.some((part) => part.kind === 'file')) return [{ kind: 'text', text: src }]
  return parts
}

export function hasWorkspaceMentions(text: string): boolean {
  return splitWorkspaceMentions(text).some((part) => part.kind === 'file')
}
