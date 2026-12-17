import type { ButtonHTMLAttributes, ReactNode } from 'react'
import { Button, type ButtonVariant } from './Button'
import { Tooltip } from './Tooltip'

type IconButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & {
  children: ReactNode
  /** 工具栏按钮使用统一的描边和交互色。 */
  toolbar?: boolean
  variant?: Extract<
    ButtonVariant,
    'default' | 'danger' | 'ghost' | 'toolbar' | 'ink'
  >
  label: string
  /** 加载中：禁用点击并向辅助技术暴露忙碌状态。 */
  loading?: boolean
  /** 关闭悬停提示（仅保留 aria-label） */
  hideTooltip?: boolean
  /** 传给 Tooltip；窄侧栏请用 right */
  tooltipPlacement?: 'top' | 'bottom' | 'left' | 'right'
}

/**
 * 全站纯图标按钮基础组件。
 * label 为必填项；默认用 Tooltip 展示 title||label，替代原生 title 气泡。
 */
export function IconButton({
  children,
  toolbar = false,
  variant,
  label,
  loading = false,
  className,
  title,
  hideTooltip = false,
  tooltipPlacement = 'top',
  ...rest
}: IconButtonProps) {
  const tip = title || label
  const button = (
    <Button
      size="icon"
      variant={variant || (toolbar ? 'toolbar' : 'ghost')}
      aria-label={label}
      className={className}
      loading={loading}
      {...rest}
    >
      {children}
    </Button>
  )
  if (hideTooltip || !tip) return button
  return (
    <Tooltip content={tip} placement={tooltipPlacement}>
      {button}
    </Tooltip>
  )
}
