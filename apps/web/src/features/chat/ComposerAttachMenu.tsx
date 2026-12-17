import { useEffect, useRef } from 'react'
import { createPortal } from 'react-dom'
import { Codicon } from '@/shared/ui/Codicon'
import {
  sliceCommandsForPreview,
  type SlashCommandItem,
} from './slashCommandList'

type ComposerAttachMenuProps = {
  open: boolean
  anchorRect: DOMRect | null
  commands: SlashCommandItem[]
  expanded: boolean
  uploadBusy?: boolean
  onSelectCommand: (item: SlashCommandItem) => void
  onExpand: () => void
  onUpload: () => void
  onClose: () => void
}

const MENU_GAP = 6
const MENU_MAX_H = 360

/**
 * 输入框 + 号下拉：Commands（默认 5 条，more 展开）与上传文件。
 * 用 bottom 贴住锚点，高度变化时向上长，避免按最大高度预留造成悬空。
 */
export function ComposerAttachMenu({
  open,
  anchorRect,
  commands,
  expanded,
  uploadBusy,
  onSelectCommand,
  onExpand,
  onUpload,
  onClose,
}: ComposerAttachMenuProps) {
  const ref = useRef<HTMLDivElement>(null)
  const preview = sliceCommandsForPreview(commands, expanded)

  useEffect(() => {
    if (!open) return
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') onClose()
    }
    let removeDoc: (() => void) | undefined
    const timer = window.setTimeout(() => {
      const onDoc = (ev: MouseEvent) => {
        if (!ref.current?.contains(ev.target as Node)) onClose()
      }
      document.addEventListener('mousedown', onDoc)
      removeDoc = () => document.removeEventListener('mousedown', onDoc)
    }, 0)
    const onScroll = (ev: Event) => {
      const target = ev.target
      if (target instanceof Node && ref.current?.contains(target)) return
      onClose()
    }
    window.addEventListener('resize', onClose)
    window.addEventListener('scroll', onScroll, true)
    document.addEventListener('keydown', onKey)
    return () => {
      window.clearTimeout(timer)
      removeDoc?.()
      document.removeEventListener('keydown', onKey)
      window.removeEventListener('resize', onClose)
      window.removeEventListener('scroll', onScroll, true)
    }
  }, [open, onClose])

  if (!open || !anchorRect || typeof document === 'undefined') return null

  const left = Math.min(
    Math.max(8, anchorRect.left),
    window.innerWidth - 280,
  )
  const bottom = Math.max(8, window.innerHeight - anchorRect.top + MENU_GAP)
  const maxHeight = Math.max(120, Math.min(MENU_MAX_H, anchorRect.top - MENU_GAP - 8))

  return createPortal(
    <div
      ref={ref}
      id="composerAttachMenu"
      className="prompt-slash-menu composer-attach-menu is-open"
      role="menu"
      aria-label="插入命令或上传文件"
      style={{
        position: 'fixed',
        zIndex: 10000,
        left,
        top: 'auto',
        right: 'auto',
        bottom,
        width: Math.max(260, Math.min(360, window.innerWidth - 16)),
        maxHeight,
      }}
    >
      <div className="prompt-slash-section" role="group" aria-label="Commands">
        <div className="prompt-slash-section-title">Commands</div>
        <ul className="prompt-slash-list">
          {preview.visible.map((item) => (
            <li
              key={'cmd:' + item.id}
              role="menuitem"
              className="prompt-slash-item"
              title={item.description || item.label}
              onMouseDown={(ev) => {
                ev.preventDefault()
                ev.stopPropagation()
                onSelectCommand(item)
              }}
            >
              <Codicon name="zap" size={14} className="prompt-slash-item-icon" />
              <span className="prompt-slash-item-label">/{item.label}</span>
              {item.description ? (
                <span className="prompt-slash-item-desc">{item.description}</span>
              ) : null}
            </li>
          ))}
        </ul>
        {preview.moreCount > 0 ? (
          <button
            type="button"
            className="prompt-slash-more"
            onMouseDown={(ev) => {
              ev.preventDefault()
              ev.stopPropagation()
              onExpand()
            }}
          >
            more
          </button>
        ) : null}
      </div>
      <div className="prompt-slash-section" role="group" aria-label="上传文件">
        <div className="prompt-slash-section-title">文件</div>
        <ul className="prompt-slash-list">
          <li
            role="menuitem"
            className={'prompt-slash-item' + (uploadBusy ? ' is-disabled' : '')}
            aria-disabled={uploadBusy || undefined}
            title="从本机选择文件加入工作区"
            onMouseDown={(ev) => {
              ev.preventDefault()
              ev.stopPropagation()
              if (uploadBusy) return
              onUpload()
            }}
          >
            <Codicon name="new-file" size={14} className="prompt-slash-item-icon" />
            <span className="prompt-slash-item-label">上传文件</span>
            <span className="prompt-slash-item-desc">从本机选择文件加入工作区</span>
          </li>
        </ul>
      </div>
    </div>,
    document.body,
  )
}
