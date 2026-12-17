import { useState, type KeyboardEvent } from 'react'
import { Codicon, DS_ICON_MD, DS_ICON_SM, IconButton } from '@/shared/ui'
import { DEFAULT_TAB_ICON, findTabType, type HostTab, type HostTabType } from '../hostContentTabs'
import { HostTabAddButton } from './HostTabAddButton'

type HostContentTabBarProps = {
  tabs: HostTab[]
  activeKey: string
  types: HostTabType[]
  /** 「+」菜单可选类型；默认与 types 相同。宿主内置页签可从这里排除。 */
  addTypes?: HostTabType[]
  onActivate: (key: string) => void
  onClose: (key: string) => void
  onAdd: (typeId: string) => void
}

function iconForTab(tab: HostTab, types: HostTabType[]): string {
  const type = findTabType(types, tab.typeId)
  return type?.icon || DEFAULT_TAB_ICON
}

/** 内容区页签条：图标 + 标题 + 关闭（悬停或聚焦时显示），右侧 + 新建。 */
export function HostContentTabBar({
  tabs,
  activeKey,
  types,
  addTypes,
  onActivate,
  onClose,
  onAdd,
}: HostContentTabBarProps) {
  const [hoverKey, setHoverKey] = useState('')
  const [focusKey, setFocusKey] = useState('')
  const menuTypes = addTypes || types

  return (
    <div className="ds-editor-tabs host-content-tabs" role="tablist" aria-label="内容区页签">
      {tabs.map((tab) => {
        const active = tab.key === activeKey
        const showClose = hoverKey === tab.key || focusKey === tab.key
        return (
          <div
            key={tab.key}
            className={'ds-editor-tab host-content-tab' + (active ? ' is-active' : '')}
            role="tab"
            aria-selected={active}
            tabIndex={active ? 0 : -1}
            onMouseDown={(event) => event.stopPropagation()}
            onMouseEnter={() => setHoverKey(tab.key)}
            onMouseLeave={() => setHoverKey((cur) => (cur === tab.key ? '' : cur))}
            onClick={() => onActivate(tab.key)}
            onKeyDown={(event: KeyboardEvent<HTMLDivElement>) => {
              if (event.key !== 'Enter' && event.key !== ' ') return
              event.preventDefault()
              onActivate(tab.key)
            }}
          >
            <span className="host-content-tab-icon">
              <Codicon name={iconForTab(tab, types)} size={DS_ICON_MD} />
            </span>
            <span className="ds-editor-tab-label host-content-tab-label" title={tab.title}>
              {tab.title}
            </span>
            <IconButton
              hideTooltip
              label={'关闭 ' + tab.title}
              className="host-content-tab-action"
              onFocus={() => setFocusKey(tab.key)}
              onBlur={() => setFocusKey((cur) => (cur === tab.key ? '' : cur))}
              onClick={(event) => {
                event.preventDefault()
                event.stopPropagation()
                onClose(tab.key)
              }}
            >
              {showClose ? (
                <Codicon name="close" size={DS_ICON_SM} className="host-content-tab-close-icon" />
              ) : (
                <span className="host-content-tab-action-spacer" aria-hidden="true" />
              )}
            </IconButton>
          </div>
        )
      })}
      <HostTabAddButton
        types={menuTypes}
        onAdd={onAdd}
        className="host-content-tab-add"
      />
    </div>
  )
}
