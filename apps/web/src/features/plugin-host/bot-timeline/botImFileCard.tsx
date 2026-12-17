/**
 * Bot IM 普通文件卡片：按扩展名分色徽章，点击 openFileAt 进 files 页签浏览。
 */
import { memo, type MouseEvent } from 'react'
import { chatRepoFacade } from '@/features/workbench/ChatRepoFacade'

type Badge = { label: string; bg: string; fg?: string }

const BY_EXT: Record<string, Badge> = {
  pdf: { label: 'PDF', bg: '#e2403a' },
  doc: { label: 'W', bg: '#2b579a' },
  docx: { label: 'W', bg: '#2b579a' },
  xls: { label: 'XLS', bg: '#1d6f42' },
  xlsx: { label: 'XLS', bg: '#1d6f42' },
  csv: { label: 'CSV', bg: '#2e9e59' },
  ppt: { label: 'P', bg: '#d24726' },
  pptx: { label: 'P', bg: '#d24726' },
  md: { label: 'MD', bg: '#4a7bd0' },
  markdown: { label: 'MD', bg: '#4a7bd0' },
  txt: { label: 'TXT', bg: '#6b7280' },
  log: { label: 'LOG', bg: '#6b7280' },
  json: { label: '{ }', bg: '#cb8a00' },
  yaml: { label: 'YML', bg: '#cb171e' },
  yml: { label: 'YML', bg: '#cb171e' },
  toml: { label: 'TML', bg: '#9c4221' },
  xml: { label: '<>', bg: '#8a5a2b' },
  html: { label: '<>', bg: '#e34c26' },
  css: { label: '#', bg: '#2965f1' },
  scss: { label: 'S', bg: '#cc6699' },
  ts: { label: 'TS', bg: '#3178c6' },
  tsx: { label: 'TSX', bg: '#3178c6' },
  js: { label: 'JS', bg: '#f0db4f', fg: '#323330' },
  jsx: { label: 'JSX', bg: '#f0db4f', fg: '#323330' },
  py: { label: 'PY', bg: '#3572a5' },
  go: { label: 'GO', bg: '#00add8' },
  rs: { label: 'RS', bg: '#c25b2c' },
  java: { label: 'J', bg: '#b07219' },
  sh: { label: 'SH', bg: '#4caf50' },
  bash: { label: 'SH', bg: '#4caf50' },
  zip: { label: 'ZIP', bg: '#a1887f' },
  tar: { label: 'TAR', bg: '#a1887f' },
  gz: { label: 'GZ', bg: '#a1887f' },
  '7z': { label: '7Z', bg: '#a1887f' },
  rar: { label: 'RAR', bg: '#a1887f' },
  png: { label: 'IMG', bg: '#26a69a' },
  jpg: { label: 'IMG', bg: '#26a69a' },
  jpeg: { label: 'IMG', bg: '#26a69a' },
  gif: { label: 'IMG', bg: '#26a69a' },
  webp: { label: 'IMG', bg: '#26a69a' },
  svg: { label: 'SVG', bg: '#ff9a00' },
  mp4: { label: 'VID', bg: '#ef6c00' },
  mov: { label: 'VID', bg: '#ef6c00' },
  mp3: { label: 'AUD', bg: '#ab47bc' },
  wav: { label: 'AUD', bg: '#ab47bc' },
}

function badgeFor(name: string): Badge {
  const base = String(name || '')
    .trim()
    .split(/[/\\]/)
    .pop() || ''
  const lower = base.toLowerCase()
  const dot = lower.lastIndexOf('.')
  const ext = dot >= 0 ? lower.slice(dot + 1) : ''
  if (ext && BY_EXT[ext]) return BY_EXT[ext]
  if (ext) return { label: ext.slice(0, 4).toUpperCase(), bg: '#6b7280' }
  return { label: 'FILE', bg: '#6b7280' }
}

export function formatFileBytes(bytes?: number): string {
  if (bytes == null || !Number.isFinite(bytes) || bytes < 0) return ''
  if (bytes < 1024) return `${Math.round(bytes)} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(bytes < 10 * 1024 ? 1 : 0)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(bytes < 10 * 1024 * 1024 ? 1 : 0)} MB`
}

export const BotImFileCard = memo(function BotImFileCard({
  path,
  name,
  bytes,
}: {
  path: string
  name: string
  bytes?: number
}) {
  const title = String(name || path || '文件').trim() || '文件'
  const openPath = String(path || '').trim()
  const badge = badgeFor(title)
  const size = formatFileBytes(bytes)

  const onOpen = (event: MouseEvent) => {
    event.preventDefault()
    event.stopPropagation()
    if (!openPath || /^https?:\/\//i.test(openPath) || openPath.startsWith('blob:') || openPath.startsWith('data:')) {
      return
    }
    void chatRepoFacade.openFileAt(openPath)
  }

  const canOpen =
    !!openPath &&
    !/^https?:\/\//i.test(openPath) &&
    !openPath.startsWith('blob:') &&
    !openPath.startsWith('data:')

  return (
    <button
      type="button"
      className={'host-bot-im-file-card' + (canOpen ? '' : ' is-disabled')}
      title={canOpen ? `在文件页签打开 ${openPath}` : title}
      disabled={!canOpen}
      onClick={onOpen}
    >
      <span
        className="host-bot-im-file-badge"
        style={{ background: badge.bg, color: badge.fg || '#fff' }}
        aria-hidden
      >
        {badge.label}
      </span>
      <span className="host-bot-im-file-meta">
        <span className="host-bot-im-file-name">{title}</span>
        {size ? <span className="host-bot-im-file-size">{size}</span> : null}
      </span>
    </button>
  )
})
