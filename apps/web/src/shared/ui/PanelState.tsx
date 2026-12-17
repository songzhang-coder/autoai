import type { ReactNode } from 'react'
type LoadingStateProps = {
  children?: ReactNode
  className?: string
  label?: string
}

/** 独立加载态指示。 */
export function LoadingState({
  children,
  className,
  label = '加载中…',
}: LoadingStateProps) {
  return (
    <div className={['ds-panel-state', 'is-loading', className || ''].filter(Boolean).join(' ')}>
      <span className="ds-spinner" aria-hidden="true" />
      <span>{children ?? label}</span>
    </div>
  )
}
