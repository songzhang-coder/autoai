import type { ButtonHTMLAttributes, ReactNode } from 'react'

export type ButtonVariant =
  | 'default'
  | 'primary'
  | 'ink'
  | 'danger'
  | 'ghost'
  | 'toolbar'
  /** 深色表面上的浅底按钮 */
  | 'onDark'
  /** 深色表面上的实心浅色主按钮 */
  | 'onDarkSolid'
type ButtonSize = 'md' | 'sm' | 'compact' | 'icon'

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: ButtonVariant
  size?: ButtonSize
  /** 加载期间禁止重复提交，并向辅助技术暴露忙碌状态。 */
  loading?: boolean
  children?: ReactNode
}

const VARIANT_CLASS: Record<ButtonVariant, string> = {
  default: '',
  primary: 'ds-btn-primary',
  ink: 'ds-btn-ink',
  danger: 'ds-btn-danger',
  ghost: 'ds-btn-ghost',
  toolbar: 'ds-btn-toolbar',
  onDark: 'ds-btn-on-dark',
  onDarkSolid: 'ds-btn-on-dark-solid',
}

const SIZE_CLASS: Record<ButtonSize, string> = {
  md: '',
  sm: 'ds-btn-sm',
  compact: 'ds-btn-compact',
  icon: 'ds-btn-icon',
}

/**
 * 全站文字按钮基础组件。
 * variant 只表达操作语义，size 只表达密度，业务 class 不再负责基础视觉。
 */
export function Button({
  variant = 'default',
  size = 'md',
  loading = false,
  className,
  type = 'button',
  disabled,
  children,
  ...rest
}: ButtonProps) {
  // 固定顺序让业务状态类只补充布局和状态，不覆盖设计系统的基础结构。
  const classes = [
    'ds-btn',
    VARIANT_CLASS[variant],
    SIZE_CLASS[size],
    loading ? 'is-loading' : '',
    className || '',
  ]
    .filter(Boolean)
    .join(' ')

  return (
    <button
      type={type}
      className={classes}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
      {...rest}
    >
      {children}
    </button>
  )
}
