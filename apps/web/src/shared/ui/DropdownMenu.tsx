import {
  useEffect,
  useId,
  useRef,
  type ReactNode,
} from 'react'
import { createPortal } from 'react-dom'
import { EmptyState } from './EmptyState'
import { LoadingState } from './PanelState'

type DropdownMenuItem = {
  id: string
  label: ReactNode
  disabled?: boolean
  danger?: boolean
}

type DropdownMenuProps = {
  open: boolean
  anchorRect: DOMRect | null
  items: DropdownMenuItem[]
  onSelect: (id: string) => void
  onClose: () => void
  loading?: boolean
  error?: ReactNode
  empty?: ReactNode
  footer?: ReactNode
  className?: string
  /** 页脚业务布局 class（勿依赖 .ds-dropdown-footer 覆写） */
  footerClassName?: string
  /** 菜单按锚点上方/下方的可用高度展开，条目多时一屏尽量列全，超出部分滚动。 */
  fitViewport?: boolean
  'aria-label'?: string
}

/**
 * 锚定下拉菜单：Portal + 视口夹取 + 外部点击/Escape 关闭。
 */
export function DropdownMenu({
  open,
  anchorRect,
  items,
  onSelect,
  onClose,
  loading,
  error,
  empty,
  footer,
  className,
  footerClassName,
  fitViewport,
  'aria-label': ariaLabel,
}: DropdownMenuProps) {
  const menuId = useId()
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') onClose()
    }
    /** 下一帧再监听外侧点击，避免打开按钮同一次点击立刻把菜单关掉。 */
    let removeDoc: (() => void) | undefined
    const timer = window.setTimeout(() => {
      const onDoc = (ev: MouseEvent) => {
        if (!ref.current?.contains(ev.target as Node)) onClose()
      }
      document.addEventListener('mousedown', onDoc)
      removeDoc = () => document.removeEventListener('mousedown', onDoc)
    }, 0)
    window.addEventListener('resize', onClose)
    window.addEventListener('scroll', onClose, true)
    document.addEventListener('keydown', onKey)
    return () => {
      window.clearTimeout(timer)
      removeDoc?.()
      document.removeEventListener('keydown', onKey)
      window.removeEventListener('resize', onClose)
      window.removeEventListener('scroll', onClose, true)
    }
  }, [open, onClose])

  if (!open || !anchorRect || typeof document === 'undefined') return null

  const menuMaxH = 320
  const edge = 8
  const gap = 4
  const spaceBelow = window.innerHeight - anchorRect.bottom - edge - gap
  const spaceAbove = anchorRect.top - edge - gap
  const openAbove = spaceBelow < 160 && spaceAbove > spaceBelow
  // fitViewport：用满锚点上/下可用高度，条目多时一屏列出，不再固定约 10 条。
  const height = fitViewport
    ? Math.max(120, openAbove ? spaceAbove : spaceBelow)
    : menuMaxH
  const top = openAbove
    ? Math.max(edge, anchorRect.top - Math.min(height, spaceAbove) - gap)
    : anchorRect.bottom + gap
  const left = Math.min(
    Math.max(edge, anchorRect.left),
    window.innerWidth - 240,
  )
  const style = fitViewport ? { top, left, maxHeight: height } : { top, left }

  return createPortal(
    <div
      ref={ref}
      id={menuId}
      className={['ds-dropdown', className || ''].filter(Boolean).join(' ')}
      style={style}
      role="menu"
      aria-label={ariaLabel}
    >
      {loading ? <LoadingState /> : null}
      {!loading && error ? (
        <EmptyState variant="error">
          {error}
        </EmptyState>
      ) : null}
      {!loading && !error && items.length === 0 ? (
        <EmptyState variant="panel">{empty || '暂无数据'}</EmptyState>
      ) : null}
      {!loading && !error
        ? items.map((item) => (
            <button
              key={item.id}
              type="button"
              role="menuitem"
              disabled={item.disabled}
              className={
                'ds-dropdown-item' + (item.danger ? ' is-danger' : '')
              }
              onClick={() => {
                if (item.disabled) return
                onSelect(item.id)
                onClose()
              }}
            >
              {item.label}
            </button>
          ))
        : null}
      {footer != null ? (
        <div
          className={['ds-dropdown-footer', footerClassName || '']
            .filter(Boolean)
            .join(' ')}
        >
          {footer}
        </div>
      ) : null}
    </div>,
    document.body,
  )
}
