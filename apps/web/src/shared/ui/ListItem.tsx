import type {
  ButtonHTMLAttributes,
  HTMLAttributes,
  ReactNode,
} from 'react'

type ListItemProps = {
  /** 主文案 */
  title: ReactNode
  /** 次要说明 */
  meta?: ReactNode
  /** 左侧附加（头像等） */
  leading?: ReactNode
  /** 右侧附加（勾选、操作等） */
  trailing?: ReactNode
  /** 选中 / 当前项 */
  active?: boolean
  /** 纵向（标题+说明）或横向紧凑 */
  density?: 'comfortable' | 'compact'
  className?: string
  /** 嵌在 DropdownMenu menuitem 内时用 div，避免套 button */
  as?: 'button' | 'div'
} & Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'title' | 'className'>

/**
 * 可选中列表行：终端目标、下拉选项等共用 hover / active。
 */
export function ListItem({
  title,
  meta,
  leading,
  trailing,
  active = false,
  density = 'comfortable',
  className,
  as = 'button',
  ...rest
}: ListItemProps) {
  const classes = [
    'ds-list-item',
    density === 'compact' ? 'ds-list-item-compact' : '',
    active ? 'is-active' : '',
    className || '',
  ]
    .filter(Boolean)
    .join(' ')

  const body = (
    <>
      {leading != null ? (
        <span className="ds-list-item-leading">{leading}</span>
      ) : null}
      <span className="ds-list-item-body">
        <span className="ds-list-item-title">{title}</span>
        {meta != null && meta !== '' ? (
          <span className="ds-list-item-meta">{meta}</span>
        ) : null}
      </span>
      {trailing != null ? (
        <span className="ds-list-item-trailing">{trailing}</span>
      ) : null}
    </>
  )

  if (as === 'div') {
    return (
      <div
        className={classes}
        aria-current={active ? 'true' : undefined}
        {...(rest as HTMLAttributes<HTMLDivElement>)}
      >
        {body}
      </div>
    )
  }

  return (
    <button
      type="button"
      className={classes}
      aria-current={active ? 'true' : undefined}
      {...rest}
    >
      {body}
    </button>
  )
}
