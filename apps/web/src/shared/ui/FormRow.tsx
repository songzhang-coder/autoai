import type { ReactNode } from 'react'

type FormRowProps = {
  label: ReactNode
  htmlFor?: string
  children: ReactNode
  hint?: ReactNode
  className?: string
}

/** 表单行：label + 控件 + 可选 hint。 */
export function FormRow({
  label,
  htmlFor,
  children,
  hint,
  className,
}: FormRowProps) {
  return (
    <div className={['ds-form-row', className || ''].filter(Boolean).join(' ')}>
      <label htmlFor={htmlFor}>{label}</label>
      {children}
      {hint != null && hint !== '' ? (
        <p className="ds-form-hint">{hint}</p>
      ) : null}
    </div>
  )
}

type FormActionsProps = {
  children: ReactNode
  className?: string
}

/** 表单底部操作区。 */
export function FormActions({ children, className }: FormActionsProps) {
  return (
    <div
      className={['ds-form-actions', className || ''].filter(Boolean).join(' ')}
    >
      {children}
    </div>
  )
}
