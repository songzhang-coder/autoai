import type { ReactNode } from 'react'

type BadgeTone =
  | 'neutral'
  | 'accent'
  | 'success'
  | 'warn'
  | 'danger'
  | 'muted'
  | 'info'
  /** 深色卡片上的浅色徽标 */
  | 'onDark'

type BadgeProps = {
  children: ReactNode
  tone?: BadgeTone
  size?: 'sm' | 'md'
  className?: string
  title?: string
}

/**
 * 状态/类型徽标：统一色调与尺寸，业务只映射 tone。
 */
export function Badge({
  children,
  tone = 'neutral',
  size = 'sm',
  className,
  title,
}: BadgeProps) {
  return (
    <span
      className={[
        'ds-badge',
        'ds-badge--' + tone,
        size === 'md' ? 'is-md' : '',
        className || '',
      ]
        .filter(Boolean)
        .join(' ')}
      title={title}
    >
      {children}
    </span>
  )
}
