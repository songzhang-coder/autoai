import { memo, useEffect, useRef, useState, type ReactNode, type SyntheticEvent } from 'react'
import { Codicon } from '@/shared/ui'
import { toolIconKind, toolShortName, type ToolIconKind } from './toolDisplay'
import { isToolRowOpen, setToolRowOpen } from '../timelineUiState'

type ToolRowFrameProps = {
  toolUseId?: string
  name: string
  /** 顶栏短名；默认走 toolShortName(name) */
  displayName?: string
  /** 悬停完整工具名 */
  nameTitle?: string
  /** 折叠列表标题（快照已算：reason || 入参一行）；超长由 CSS 按行宽省略 */
  title: string
  statusLabel: string
  statusClass: string
  /** 进行中：按 startedAt 每秒刷新「已跑 Ns」 */
  startedAt?: string
  defaultOpen?: boolean
  /** 附加到 .chat-tool-row 的修饰 class，如 chat-tool-row--bash */
  modifierClass?: string
  /** 用户展开时回调（历史摘要补详情）。 */
  onOpen?: () => void
  children?: ReactNode
}

/** 进行中且有 startedAt 时按秒重算状态文案；完成后直接用快照 label。 */
function useLiveRunningStatusLabel(
  statusLabel: string,
  statusClass: string,
  startedAt?: string,
): string {
  const [, setTick] = useState(0)
  const running = statusClass === 'is-running' && !!String(startedAt || '').trim()
  useEffect(() => {
    if (!running) return
    const id = window.setInterval(() => setTick((n) => n + 1), 1000)
    return () => window.clearInterval(id)
  }, [running, startedAt])
  if (!running) return statusLabel
  const startMs = Date.parse(String(startedAt))
  if (!Number.isFinite(startMs)) return statusLabel
  const sec = Math.max(0, Math.floor((Date.now() - startMs) / 1000))
  const quiet = statusLabel.includes('暂无新输出') ? ' · 暂无新输出' : ''
  return '进行中 · 已跑 ' + sec + 's' + quiet
}

/** 工具行图标：按类型映射到 Cursor codicon。 */
function ToolRowIcon({ kind }: { kind: ToolIconKind }) {
  const name =
    kind === 'file'
      ? 'file'
      : kind === 'search'
        ? 'search'
        : kind === 'terminal'
          ? 'terminal'
          : kind === 'mcp'
            ? 'mcp'
            : kind === 'agent'
              ? 'robot'
              : 'tools'
  return <Codicon name={name} size={14} className="chat-tool-icon-svg" />
}

/**
 * 工具行骨架：折叠顶栏只画 title，超长按行宽 CSS 省略。
 * 展开态按 toolUseId 记住，流式刷新 remount 后仍保持打开。
 */
export const ToolRowFrame = memo(function ToolRowFrame({
  toolUseId,
  name,
  displayName,
  nameTitle,
  title,
  statusLabel,
  statusClass,
  startedAt,
  defaultOpen,
  modifierClass,
  onOpen,
  children,
}: ToolRowFrameProps) {
  const shortName = toolShortName(name, displayName)
  const iconKind = toolIconKind(name, modifierClass)
  const rowClass = ['chat-tool-row', modifierClass || '']
    .filter(Boolean)
    .join(' ')
  const listTitle = String(title || name).replace(/\s+/g, ' ').trim() || name
  const liveStatusLabel = useLiveRunningStatusLabel(statusLabel, statusClass, startedAt)
  const rememberedOpen = isToolRowOpen(String(toolUseId || ''))
  // 同一次展开只拉一次详情：invalidate remount 会再走 ref/toggle，不能重复 onOpen。
  const detailRequested = useRef(false)

  /** 用户点开/收起时写入记忆，供后续 remount 恢复。 */
  const onToggle = (event: SyntheticEvent<HTMLDetailsElement>) => {
    const id = String(toolUseId || '').trim()
    const open = event.currentTarget.open
    if (id) setToolRowOpen(id, open)
    if (!open) {
      detailRequested.current = false
      return
    }
    if (detailRequested.current) return
    detailRequested.current = true
    onOpen?.()
  }

  return (
    <details
      className={rowClass}
      data-tool-use-id={toolUseId || undefined}
      onToggle={onToggle}
      ref={(el) => {
        // 非受控：只在挂载时按记忆恢复展开；详情由 toggle 拉一次，避免 remount 刷接口。
        if (!el) return
        if (!(defaultOpen || rememberedOpen)) return
        if (el.open) return
        el.open = true
      }}
    >
      <summary
        className="chat-tool-row-summary"
        aria-label={`${listTitle} ${shortName} ${liveStatusLabel}`}
      >
        <span className="chat-tool-icon" aria-hidden="true">
          <ToolRowIcon kind={iconKind} />
        </span>
        <span className="chat-tool-title" title={listTitle}>
          {listTitle}
        </span>
        <span className="chat-tool-meta" title={nameTitle || name}>
          {shortName}
        </span>
        <span className={`chat-tool-status ${statusClass}`}>{liveStatusLabel}</span>
        <span className="chat-tool-chevron" aria-hidden="true" />
      </summary>
      {children ? <div className="chat-tool-detail">{children}</div> : null}
    </details>
  )
})
