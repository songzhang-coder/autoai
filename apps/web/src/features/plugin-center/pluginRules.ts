/**
 * 插件卡片的展示与操作规则：徽标、版本文案、可用操作。
 */
import type { PluginRow } from './api'

export type ListTab = 'installed' | 'store'

/** 安装、更新到商店最新版本，删除即卸载；平台记录后对齐各终端工作空间。 */
export type PluginAction = 'install' | 'update' | 'remove'

/** 卡片徽标：商店栏已装的标「已安装」；本地栏平台加载不了的标「不可用」，其余按 git 状态标「已修改」「待合并」。 */
export function badgeOf(row: PluginRow, tab: ListTab): string {
  if (tab === 'store') return row.installed ? '已安装' : ''
  if (row.unavailable) return '不可用'
  if (row.dirty) return '已修改'
  if (row.ahead > 0) return '待合并'
  return ''
}

/** 版本文案：已装版本，商店有新版本时附带提示。 */
export function versionLabel(row: PluginRow, tab: ListTab): string {
  const v = row.version.trim()
  if (tab === 'installed' && row.updateAvailable) return (v ? v + ' · ' : '') + '有新版本'
  return v
}

/**
 * 当前栏目下卡片可做的操作：
 * - 商店栏：未装可安装；
 * - 本地栏：商店有新版本可更新；可删除（本插件除外，删了就没有入口装回）。
 */
export function actionsOf(row: PluginRow, tab: ListTab, selfPlugin: string): PluginAction[] {
  if (tab === 'store') return row.installed ? [] : ['install']
  const out: PluginAction[] = []
  if (row.updateAvailable) out.push('update')
  if (row.name !== selfPlugin) out.push('remove')
  return out
}

export const ACTION_LABEL: Record<PluginAction, string> = {
  install: '安装',
  update: '更新',
  remove: '删除',
}

/** 按名称、说明做本地搜索过滤。 */
export function matchQuery(row: { displayName: string; name: string; description: string }, query: string): boolean {
  const q = query.trim().toLowerCase()
  if (!q) return true
  return [row.displayName, row.name, row.description].some((text) =>
    text.toLowerCase().includes(q),
  )
}
