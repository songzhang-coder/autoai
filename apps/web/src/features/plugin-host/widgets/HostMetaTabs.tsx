/**
 * composer meta 共用的内置页签：长任务 / 执行共用壳。
 * 对齐帮助页：顶栏工具条 + 铺满正文。
 */

import type { ReactNode } from 'react'
import { Codicon, DS_ICON_SM } from '@/shared/ui'
import type { HostTabType } from '../hostContentTabs'

export const LONG_TASKS_TAB_TYPE_ID = 'builtin:long-tasks'
export const CONTEXT_USAGE_TAB_TYPE_ID = 'builtin:context-usage'

export const LONG_TASKS_TAB_TYPE: HostTabType = {
  id: LONG_TASKS_TAB_TYPE_ID,
  title: '长任务',
  icon: 'tasklist',
}

export const CONTEXT_USAGE_TAB_TYPE: HostTabType = {
  id: CONTEXT_USAGE_TAB_TYPE_ID,
  title: 'Context',
  icon: 'pie-chart',
}

export const COMPOSER_META_TAB_TYPES: HostTabType[] = [
  LONG_TASKS_TAB_TYPE,
  CONTEXT_USAGE_TAB_TYPE,
]

export function isComposerMetaTabType(typeId: string): boolean {
  const id = String(typeId || '').trim()
  return id === LONG_TASKS_TAB_TYPE_ID || id === CONTEXT_USAGE_TAB_TYPE_ID
}

type HostMetaTabShellProps = {
  title: string
  icon: string
  /** 顶栏右侧补充文案（如「进行中」）。 */
  meta?: string
  /** 页签本身已有标题时，页内不再画一层顶栏。 */
  toolbar?: boolean
  children: ReactNode
  /** 执行页签正文需纵向 flex，不滚动外壳。 */
  bodyClassName?: string
}

/** 插件列正文壳：顶栏 + 正文，对齐帮助页签观感。 */
export function HostMetaTabShell({
  title,
  icon,
  meta,
  toolbar = true,
  children,
  bodyClassName,
}: HostMetaTabShellProps) {
  return (
    <div className="host-plugin-pane" role="region" aria-label={title}>
      {toolbar ? (
        <header className="host-plugin-pane-toolbar">
          <Codicon name={icon} size={DS_ICON_SM} className="host-plugin-pane-toolbar-icon" />
          <span className="host-plugin-pane-toolbar-title">{title}</span>
          {meta ? <span className="host-plugin-pane-toolbar-meta">{meta}</span> : null}
        </header>
      ) : null}
      <div
        className={
          'host-plugin-pane-body' + (bodyClassName ? ' ' + bodyClassName : '')
        }
      >
        {children}
      </div>
    </div>
  )
}
