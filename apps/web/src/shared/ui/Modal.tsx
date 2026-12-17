import { useEffect, useId, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Codicon } from './Codicon'
import { IconButton } from './IconButton'

type ModalSize = 'sm' | 'md' | 'lg' | 'xl'

type ModalProps = {
  open: boolean
  title: ReactNode
  onClose: () => void
  children: ReactNode
  /** 标题下说明（Codex DialogHeader subtitle） */
  meta?: ReactNode
  /** 底部操作；不传则不渲染（展示型弹窗只靠右上角关闭） */
  footer?: ReactNode
  size?: ModalSize
  /** 点击遮罩是否关闭，默认 true */
  closeOnBackdrop?: boolean
  /** 按 Escape 是否关闭，默认 true */
  closeOnEscape?: boolean
  className?: string
  dialogClassName?: string
  bodyClassName?: string
  /** 无障碍：dialog 的 labelledby，默认自动生成 */
  titleId?: string
  /** 是否显示右上角关闭，默认 true */
  showClose?: boolean
}

const SIZE_CLASS: Record<ModalSize, string> = {
  sm: 'ds-modal-dialog-sm',
  md: '',
  lg: 'ds-modal-dialog-lg',
  xl: 'ds-modal-dialog-xl',
}

/**
 * 通用弹层：对齐 OpenAI Codex DialogLayout
 * （圆角 24 / 毛玻璃 / 细 ring / 关闭绝对右上 / 标题块在内容流内）。
 */
export function Modal({
  open,
  title,
  onClose,
  children,
  meta,
  footer,
  size = 'md',
  closeOnBackdrop = true,
  closeOnEscape = true,
  className,
  dialogClassName,
  bodyClassName,
  titleId: titleIdProp,
  showClose = true,
}: ModalProps) {
  const autoId = useId()
  const titleId = titleIdProp || autoId

  useEffect(() => {
    if (!open) return
    const onKey = (ev: KeyboardEvent) => {
      if (closeOnEscape && ev.key === 'Escape') onClose()
    }
    document.addEventListener('keydown', onKey)
    document.body.classList.add('ds-modal-open')
    return () => {
      document.removeEventListener('keydown', onKey)
      document.body.classList.remove('ds-modal-open')
    }
  }, [open, onClose, closeOnEscape])

  if (!open) return null

  const dialogClasses = [
    'ds-modal-dialog',
    SIZE_CLASS[size],
    dialogClassName || '',
  ]
    .filter(Boolean)
    .join(' ')

  return createPortal(
    <div
      className={['ds-modal', 'is-open', className || ''].filter(Boolean).join(' ')}
      aria-hidden="false"
    >
      <div
        className="ds-modal-backdrop"
        onClick={closeOnBackdrop ? onClose : undefined}
      />
      <div
        className={dialogClasses}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
      >
        {showClose ? (
          <IconButton
            type="button"
            className="ds-modal-close"
            label="关闭"
            hideTooltip
            onClick={onClose}
          >
            <Codicon name="close" size={14} />
          </IconButton>
        ) : null}
        <div className="ds-modal-panel">
          <div className="ds-modal-header">
            <div id={titleId} className="ds-modal-title" role="heading" aria-level={2}>
              {title}
            </div>
            {meta != null && meta !== '' ? (
              <p className="ds-modal-meta">{meta}</p>
            ) : null}
          </div>
          <div
            className={['ds-modal-body', bodyClassName || '']
              .filter(Boolean)
              .join(' ')}
          >
            {children}
          </div>
          {footer != null ? (
            <div className="ds-modal-foot">{footer}</div>
          ) : null}
        </div>
      </div>
    </div>,
    document.body,
  )
}
