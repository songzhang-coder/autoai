import {
  forwardRef,
  type InputHTMLAttributes,
  type ReactNode,
  type SelectHTMLAttributes,
  type TextareaHTMLAttributes,
} from 'react'

export type FieldSize = 'md' | 'sm'

type InputProps = Omit<InputHTMLAttributes<HTMLInputElement>, 'size'> & {
  label?: ReactNode
  hint?: ReactNode
  htmlFor?: string
  containerClassName?: string
  /** md 默认；sm 用于工具栏/侧栏，圆角仍用 --ds-radius-sm */
  size?: FieldSize
  /** 原生 size 属性：压低 input 固有最小宽度（默认约 20ch） */
  htmlSize?: number
}

/** 带可选 label/hint 的文本输入，并透传引用供焦点管理场景使用。 */
export const Input = forwardRef<HTMLInputElement, InputProps>(function Input({
    label,
    hint,
    htmlFor,
    containerClassName,
    className,
    id,
    size = 'md',
    htmlSize,
    ...rest
  }, ref) {
  const inputId = id || htmlFor
  const field = (
    <input
      id={inputId}
      ref={ref}
      size={htmlSize}
      className={[
        'ds-input',
        size === 'sm' ? 'ds-input-sm' : '',
        className || '',
      ]
        .filter(Boolean)
        .join(' ')}
      {...rest}
    />
  )
  if (label == null && hint == null) return field
  return (
    <div className={['ds-form-row', containerClassName || ''].filter(Boolean).join(' ')}>
      {label != null ? <label htmlFor={inputId}>{label}</label> : null}
      {field}
      {hint != null && hint !== '' ? <p className="ds-form-hint">{hint}</p> : null}
    </div>
  )
})

type SelectProps = Omit<SelectHTMLAttributes<HTMLSelectElement>, 'size'> & {
  label?: ReactNode
  hint?: ReactNode
  containerClassName?: string
  size?: FieldSize
}

/** 带可选 label/hint 的下拉选择。 */
export function Select({
  label,
  hint,
  containerClassName,
  className,
  id,
  children,
  size = 'md',
  ...rest
}: SelectProps) {
  const field = (
    <select
      id={id}
      className={[
        'ds-input',
        size === 'sm' ? 'ds-input-sm' : '',
        className || '',
      ]
        .filter(Boolean)
        .join(' ')}
      {...rest}
    >
      {children}
    </select>
  )
  if (label == null && hint == null) return field
  return (
    <div className={['ds-form-row', containerClassName || ''].filter(Boolean).join(' ')}>
      {label != null ? <label htmlFor={id}>{label}</label> : null}
      {field}
      {hint != null && hint !== '' ? <p className="ds-form-hint">{hint}</p> : null}
    </div>
  )
}

type TextAreaProps = TextareaHTMLAttributes<HTMLTextAreaElement> & {
  label?: ReactNode
  hint?: ReactNode
  containerClassName?: string
}

/** 带可选 label/hint 的多行文本。 */
export function TextArea({
  label,
  hint,
  containerClassName,
  className,
  id,
  ...rest
}: TextAreaProps) {
  const field = (
    <textarea
      id={id}
      className={['ds-input', 'ds-textarea', className || ''].filter(Boolean).join(' ')}
      {...rest}
    />
  )
  if (label == null && hint == null) return field
  return (
    <div className={['ds-form-row', containerClassName || ''].filter(Boolean).join(' ')}>
      {label != null ? <label htmlFor={id}>{label}</label> : null}
      {field}
      {hint != null && hint !== '' ? <p className="ds-form-hint">{hint}</p> : null}
    </div>
  )
}
