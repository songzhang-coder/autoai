import {
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from 'react'
import { Input, type FieldSize } from './Input'
import { Codicon, DS_ICON_SM } from './Codicon'
import { IconButton } from './IconButton'
import { EmptyState } from './EmptyState'

type ComboboxOption = {
  value: string
  label: ReactNode
  searchText?: string
  /** 触发器展示文案；缺省用 label。展开且未输入时保持此项，避免选择时闪成空串。 */
  displayLabel?: string
}

type ComboboxProps = {
  value: string
  options: ComboboxOption[]
  onChange: (value: string) => void
  placeholder?: string
  disabled?: boolean
  id?: string
  className?: string
  emptyText?: string
  maxItems?: number
  /** 有选中值时显示清空按钮，点击后 onChange('')。 */
  clearable?: boolean
  /** 输入密度；sm 用于工具栏 / 侧栏 */
  size?: FieldSize
  /** 建议列表展开方向；top 用于底部工具栏避免被裁剪 */
  placement?: 'bottom' | 'top'
  /** 无边框轻量态：图标+文本触发，用于 Composer meta 等场景 */
  plain?: boolean
  /** plain 态前置图标 */
  leading?: ReactNode
  /** 下拉底部操作区（如「创建本地项目」） */
  footer?: ReactNode
  'aria-label'?: string
}

/**
 * 可搜索组合框：过滤、键盘导航、空态与失焦恢复。
 * 项目/分支/环境选择等场景复用。
 */
export function Combobox({
  value,
  options,
  onChange,
  placeholder,
  disabled,
  id,
  className,
  emptyText = '无匹配项',
  maxItems = 80,
  clearable = false,
  size = 'md',
  placement = 'bottom',
  plain = false,
  leading,
  footer,
  'aria-label': ariaLabel,
}: ComboboxProps) {
  const listId = useId()
  const rootRef = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [highlight, setHighlight] = useState(0)

  const selected = options.find((item) => item.value === value)
  const selectedDisplay = selected
    ? selected.displayLabel ?? String(selected.label)
    : value
  // 展开时用 query（默认空串）占位，便于直接键入搜索；收起后恢复选中展示。
  const display = open ? query : selectedDisplay

  const filtered = useMemo(() => {
    const pinned = options.filter((item) => !String(item.value || '').trim())
    const rest = options.filter((item) => String(item.value || '').trim())
    const q = query.trim().toLowerCase()
    const list = !q
      ? rest
      : rest.filter((item) => {
          const hay = (item.searchText || String(item.label) + ' ' + item.value)
            .toLowerCase()
          return hay.includes(q)
        })
    return [...pinned, ...list.slice(0, maxItems)]
  }, [options, query, maxItems])

  useEffect(() => {
    if (!open) return
    const onDoc = (ev: MouseEvent) => {
      if (!rootRef.current?.contains(ev.target as Node)) {
        setOpen(false)
        setQuery('')
      }
    }
    document.addEventListener('mousedown', onDoc)
    return () => document.removeEventListener('mousedown', onDoc)
  }, [open])

  /** 打开下拉：清空搜索词，先列出全部选项，再键入过滤。 */
  function openForSearch() {
    setOpen(true)
    if (!open) setQuery('')
    setHighlight(0)
  }

  /** 上下键高亮、Enter 选中、Escape 关闭。 */
  function onKeyDown(ev: KeyboardEvent<HTMLInputElement>) {
    if (ev.key === 'ArrowDown') {
      ev.preventDefault()
      if (!open) openForSearch()
      else setHighlight((h) => Math.min(h + 1, Math.max(filtered.length - 1, 0)))
      return
    }
    if (ev.key === 'ArrowUp') {
      ev.preventDefault()
      setHighlight((h) => Math.max(h - 1, 0))
      return
    }
    if (ev.key === 'Enter' && open && filtered[highlight]) {
      ev.preventDefault()
      onChange(filtered[highlight].value)
      setOpen(false)
      setQuery('')
      return
    }
    if (ev.key === 'Escape') {
      setOpen(false)
      setQuery('')
    }
  }

  const showClear = clearable && !!String(value || '').trim() && !disabled

  return (
    <div
      ref={rootRef}
      className={[
        'ds-combobox',
        size === 'sm' ? 'ds-combobox--sm' : '',
        placement === 'top' ? 'ds-combobox--placement-top' : '',
        plain ? 'ds-combobox--plain' : '',
        showClear ? 'has-clear' : '',
        open ? 'is-open' : '',
        className || '',
      ]
        .filter(Boolean)
        .join(' ')}
    >
      {leading ? (
        <span className="ds-combobox-leading" aria-hidden="true">
          {leading}
        </span>
      ) : null}
      {/* plain：用镜像文案撑开宽度，输入框贴合可见文字，避免默认 20ch / 100% 留白 */}
      <span
        className={plain ? 'ds-combobox-plain-grow' : undefined}
        data-value={plain ? String(display || placeholder || '') : undefined}
      >
        <Input
          id={id}
          size={size}
          // plain 必须压到 1，否则浏览器按默认 size=20 撑出大块空白。
          htmlSize={plain ? 1 : undefined}
          role="combobox"
          aria-expanded={open}
          aria-controls={listId}
          aria-autocomplete="list"
          aria-label={ariaLabel}
          disabled={disabled}
          placeholder={placeholder}
          value={display}
          className={plain ? 'ds-input-plain' : undefined}
          // 自管建议列表；关掉浏览器原生历史，避免与 ds-combobox-list 叠两层。
          autoComplete="off"
          autoCorrect="off"
          spellCheck={false}
          onFocus={openForSearch}
          onClick={openForSearch}
          onChange={(ev) => {
            setOpen(true)
            setQuery(ev.target.value)
            setHighlight(0)
          }}
          onKeyDown={onKeyDown}
          onBlur={() => {
            window.setTimeout(() => {
              if (!rootRef.current?.contains(document.activeElement)) {
                setOpen(false)
                setQuery('')
              }
            }, 0)
          }}
        />
      </span>
      {showClear ? (
        <IconButton
          type="button"
          className="ds-combobox-clear"
          label="清空"
          hideTooltip
          tabIndex={-1}
          onMouseDown={(ev) => {
            ev.preventDefault()
            onChange('')
            setOpen(false)
            setQuery('')
          }}
        >
          <Codicon name="close" size={DS_ICON_SM} />
        </IconButton>
      ) : null}
      {open ? (
        <div className="ds-combobox-panel">
          <ul id={listId} className="ds-combobox-list" role="listbox">
            {filtered.length === 0 ? (
              <li className="ds-combobox-empty" role="presentation">
                <EmptyState>{emptyText}</EmptyState>
              </li>
            ) : (
              filtered.map((item, index) => (
                <li
                  key={item.value}
                  role="option"
                  aria-selected={index === highlight}
                  className={
                    'ds-combobox-option' +
                    (index === highlight ? ' is-active' : '')
                  }
                  onMouseDown={(ev) => {
                    ev.preventDefault()
                    onChange(item.value)
                    setOpen(false)
                    setQuery('')
                  }}
                  onMouseEnter={() => setHighlight(index)}
                >
                  {item.label}
                </li>
              ))
            )}
          </ul>
          {footer != null ? (
            <div
              className="ds-combobox-footer"
              onMouseDown={(ev) => {
                // 避免点 footer 时触发器失焦导致按钮 click 丢失。
                ev.preventDefault()
              }}
              onClick={() => {
                setOpen(false)
                setQuery('')
              }}
            >
              {footer}
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
