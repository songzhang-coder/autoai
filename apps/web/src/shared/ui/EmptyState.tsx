import type { ReactNode } from 'react'

type EmptyStateVariant = 'inline' | 'panel' | 'error'

type EmptyStateProps = {
  children: ReactNode
  /** 语义变体：inline / panel / error */
  variant?: EmptyStateVariant
  className?: string
  id?: string
  hidden?: boolean
  /** 可点击空态（如「点击添加」） */
  onClick?: () => void
  role?: string
  tabIndex?: number
}

/** 面板空态 / 错误态 / 可点击引导空态。 */
export function EmptyState({
  children,
  variant = 'inline',
  className,
  id,
  hidden,
  onClick,
  role,
  tabIndex,
}: EmptyStateProps) {
  if (hidden) return null
  return (
    <div
      id={id}
      className={[
        'ds-empty',
        variant === 'panel' ? 'is-block' : '',
        variant === 'error' ? 'is-error' : '',
        onClick ? 'is-action' : '',
        className || '',
      ]
        .filter(Boolean)
        .join(' ')}
      hidden={hidden}
      onClick={onClick}
      onKeyDown={
        onClick
          ? (ev) => {
              if (ev.key === 'Enter' || ev.key === ' ') {
                ev.preventDefault()
                onClick()
              }
            }
          : undefined
      }
      role={role || (onClick ? 'button' : undefined)}
      tabIndex={tabIndex ?? (onClick ? 0 : undefined)}
    >
      {children}
    </div>
  )
}
