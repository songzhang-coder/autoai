import { useEffect, useId, type ReactNode } from 'react'
import { createPortal } from 'react-dom'

type ModalProps = {
  title: ReactNode
  onClose: () => void
  children: ReactNode
  footer?: ReactNode
  size?: 'sm' | 'md'
  /** 提交中禁止遮罩、Esc 与关闭按钮关闭。 */
  locked?: boolean
}

/** 插件中心弹窗壳：portal 到 body，避免被设置弹窗 overflow / backdrop-filter 裁切。 */
export function Modal({ title, onClose, children, footer, size = 'md', locked = false }: ModalProps) {
  const titleId = useId()

  useEffect(() => {
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape' && !locked) onClose()
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [onClose, locked])

  if (typeof document === 'undefined') return null

  return createPortal(
    <div className="pc-modal">
      <div className="pc-modal-backdrop" onClick={locked ? undefined : onClose} />
      <div
        className={'pc-modal-dialog' + (size === 'sm' ? ' is-sm' : '')}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
      >
        <div className="pc-modal-head">
          <h2 id={titleId} className="pc-modal-title">
            {title}
          </h2>
          <button type="button" className="pc-modal-close" aria-label="关闭" disabled={locked} onClick={onClose}>
            &times;
          </button>
        </div>
        <div className="pc-modal-body">{children}</div>
        {footer != null ? <div className="pc-modal-foot">{footer}</div> : null}
      </div>
    </div>,
    document.body,
  )
}
