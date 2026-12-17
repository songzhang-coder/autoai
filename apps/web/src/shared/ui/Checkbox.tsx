import type { InputHTMLAttributes, ReactNode } from 'react'

type CheckboxProps = Omit<InputHTMLAttributes<HTMLInputElement>, 'type'> & {
  label: ReactNode
}

/**
 * 勾选控件：统一 label 布局与焦点态。
 * 业务只声明文案与受控 checked，不再手写原生 checkbox 壳。
 */
export function Checkbox({
  label,
  className,
  id,
  ...rest
}: CheckboxProps) {
  return (
    <label
      className={['ds-check', className || ''].filter(Boolean).join(' ')}
      htmlFor={id}
    >
      <input id={id} type="checkbox" className="ds-check-input" {...rest} />
      <span className="ds-check-label">{label}</span>
    </label>
  )
}
