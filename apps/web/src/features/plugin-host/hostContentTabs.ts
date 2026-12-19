/**
 * 宿主内容区页签：插件 views 目录与已打开的插件页签实例（按助手 bot 分架）。
 * 中间聊天列不走 tabs，只绑 layout.mainSessionId；插件运行上下文在渲染时按中间列注入。
 */

import type { PluginViewContribution } from '@/features/plugins/contributionHost'
import { layoutStorageKey } from './hostContentTabsStorage'
import { syncActiveShelf } from './hostContentTabsLayout'

export {
  adoptBotShelf,
  bindMainChatSession,
  clampLayoutColumns,
  dropBotShelf,
  mainChatSessionId,
  pluginCollapsedChrome,
  setPluginPanelWidth,
  setSidebarWidth,
  shelfOf,
  switchBotTabs,
  syncActiveShelf,
  tabsForMount,
  togglePluginPanel,
  unbindMainChatSession,
  writeShelf,
} from './hostContentTabsLayout'

export { loadLayout, parseLayout } from './hostContentTabsStorage'

export type HostTabType = {
  id: string
  title: string
  plugin?: string
  viewId?: string
  icon?: string
}

export type HostTab = {
  key: string
  typeId: string
  title: string
  closable: true
  /** 页签级工作空间覆盖（远控等）：不改会话全局 WS_WORKSPACE_DEVICE。 */
  workspaceDevice?: string
  workspaceDeviceLabel?: string
}

export type HostTabWorkspace = {
  workspaceDevice?: string
  workspaceDeviceLabel?: string
}

/** 单个助手的插件页签架子（页签列表 + 激活态 + 列开合）。 */
export type BotTabShelf = {
  tabs: HostTab[]
  activePluginKey: string
  pluginPanelOpen: boolean
}

/**
 * 宿主内容区布局（三段式双列）。
 *
 * - tabs / activePluginKey / pluginPanelOpen：当前助手的工作副本（= tabsByBot[activeBotId]）。
 * - tabsByBot：各助手的页签架子；切 bot 时换架。
 * - activeBotId：当前架子所属助手。
 * - mainSessionId：中间聊天列绑定的会话 id。
 * - activeKey：当前聚焦区激活 key（聚焦插件列时 = activePluginKey；聚焦聊天列时为空）。
 * - pluginPanelWidth / sidebarWidth：列宽，整站一份，持久化到 localStorage。
 */
export type HostTabLayout = {
  tabs: HostTab[]
  activeKey: string
  mainSessionId: string
  activeBotId: string
  tabsByBot: Record<string, BotTabShelf>
  activePluginKey: string
  pluginPanelOpen: boolean
  pluginPanelWidth: number
  /** 左侧会话栏宽度（px），与插件列一并持久化。 */
  sidebarWidth: number
}

/** 默认插件列宽：兼顾「远程桌面」等画面类页签，过窄时 remote 分辨率会挤。 */
export const DEFAULT_PLUGIN_PANEL_WIDTH = 520
export const MIN_PLUGIN_PANEL_WIDTH = 320
/** 会话列最小宽度：拖拽分隔条时，插件列上限 = 容器可用宽 - 此值。 */
export const MIN_CHAT_COLUMN_WIDTH = 320
/** 左侧头像轨宽度；布局持久化里的 sidebarWidth 仍用 DEFAULT 作兼容默认。 */
export const DEFAULT_SIDEBAR_WIDTH = 256
export const SIDEBAR_COLLAPSED_WIDTH = 52
export const MIN_SIDEBAR_WIDTH = SIDEBAR_COLLAPSED_WIDTH
export const MAX_SIDEBAR_WIDTH = SIDEBAR_COLLAPSED_WIDTH
/** 分隔条占位宽，算三段可用宽时扣掉。 */
export const HOST_COLUMN_RESIZER_WIDTH = 4

export const EMPTY_SHELF: BotTabShelf = {
  tabs: [],
  activePluginKey: '',
  pluginPanelOpen: false,
}

export const EMPTY_LAYOUT: HostTabLayout = {
  tabs: [],
  activeKey: '',
  mainSessionId: '',
  activeBotId: '',
  tabsByBot: {},
  activePluginKey: '',
  pluginPanelOpen: false,
  pluginPanelWidth: DEFAULT_PLUGIN_PANEL_WIDTH,
  sidebarWidth: SIDEBAR_COLLAPSED_WIDTH,
}

function trim(value: unknown): string {
  return String(value ?? '').trim()
}

export function viewTypeId(plugin: string, viewId: string): string {
  return trim(plugin) + ':' + trim(viewId)
}

/** 视图未声明 icon 时的页签图标。 */
export const DEFAULT_TAB_ICON = 'tasklist'

/** 从插件 views 生成页签类型目录（仅插件，不含内置聊天）。 */
export function catalogFromViews(views: PluginViewContribution[]): HostTabType[] {
  const sorted = [...views]
    .filter((row) => !row.hidden)
    .sort((a, b) => (a.order || 0) - (b.order || 0))
  return sorted.map((row) => {
    const id = viewTypeId(row.plugin, row.id)
    return {
      id,
      title: trim(row.title) || trim(row.id) || id,
      plugin: row.plugin,
      viewId: row.id,
      icon: trim(row.icon) || DEFAULT_TAB_ICON,
    }
  })
}

/** 执行页签 type 前缀（builtin:session-detail:<sessionId>）。 */
const SESSION_DETAIL_TYPE_PREFIX = 'builtin:session-detail:'
/** 变更页签 type 前缀（builtin:session-changes:<sessionId>）。 */
const SESSION_CHANGES_TYPE_PREFIX = 'builtin:session-changes:'
/** 通话页签 type 前缀（builtin:voice-call:<sessionId>）。 */
const VOICE_CALL_TYPE_PREFIX = 'builtin:voice-call:'

export function findTabType(catalog: HostTabType[], typeId: string): HostTabType | undefined {
  const id = trim(typeId)
  const hit = catalog.find((row) => row.id === id)
  if (hit) return hit
  // 带会话后缀的执行页签：图标/标题回落到目录里的 builtin:session-detail。
  if (id.startsWith(SESSION_DETAIL_TYPE_PREFIX)) {
    return catalog.find((row) => row.id === 'builtin:session-detail')
  }
  if (id.startsWith(SESSION_CHANGES_TYPE_PREFIX)) {
    return catalog.find((row) => row.id === 'builtin:session-changes')
  }
  if (id.startsWith(VOICE_CALL_TYPE_PREFIX)) {
    return catalog.find((row) => row.id === 'builtin:voice-call')
  }
  return undefined
}

function newTabKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  return 'tab-' + Date.now() + '-' + Math.random().toString(16).slice(2)
}

/** 标题未占用则原样使用，否则「标题 2」「标题 3」。 */
export function nextInstanceTitle(tabs: HostTab[], typeId: string, baseTitle: string): string {
  const base = trim(baseTitle) || trim(typeId) || 'tab'
  if (!tabs.some((tab) => tab.title === base)) return base
  let n = 2
  while (tabs.some((tab) => tab.title === base + ' ' + n)) n += 1
  return base + ' ' + n
}

export function createTab(
  tabs: HostTab[],
  type: HostTabType,
  key?: string,
  title?: string,
  workspace?: HostTabWorkspace,
): HostTab {
  const base = trim(title) || type.title
  const device = trim(workspace?.workspaceDevice)
  const label = trim(workspace?.workspaceDeviceLabel)
  return {
    key: trim(key) || newTabKey(),
    typeId: type.id,
    title: nextInstanceTitle(tabs, type.id, base),
    closable: true,
    ...(device ? { workspaceDevice: device } : {}),
    ...(device && label ? { workspaceDeviceLabel: label } : {}),
  }
}

export type ActivateTabOpts = {
  /** 是否展开右侧插件列；默认 true。收起态缩略窗跟页签时传 false。 */
  expand?: boolean
}

/**
 * 激活插件页签：更新 activePluginKey，默认展开右侧列并聚焦插件列。
 * expand:false 时只切活跃页签，不改 pluginPanelOpen。
 */
export function activateTab(
  layout: HostTabLayout,
  key: string,
  opts?: ActivateTabOpts,
): HostTabLayout {
  const id = trim(key)
  const tab = layout.tabs.find((row) => row.key === id)
  if (!tab) return layout
  const expand = opts?.expand !== false
  if (
    layout.activePluginKey === id &&
    layout.activeKey === id &&
    (!expand || layout.pluginPanelOpen)
  ) {
    return layout
  }
  if (!expand) {
    return {
      ...layout,
      activePluginKey: id,
      activeKey: id,
    }
  }
  return {
    ...layout,
    activePluginKey: id,
    activeKey: id,
    pluginPanelOpen: true,
  }
}

/** 关闭插件页签；聊天列不在 tabs 里。 */
export function closeTab(layout: HostTabLayout, key: string): HostTabLayout {
  const id = trim(key)
  const idx = layout.tabs.findIndex((tab) => tab.key === id)
  if (idx < 0) return layout
  const tabs = layout.tabs.filter((tab) => tab.key !== id)
  let activePluginKey = layout.activePluginKey
  let pluginPanelOpen = layout.pluginPanelOpen

  if (activePluginKey === id) {
    const neighbor = tabs[Math.min(idx, tabs.length - 1)]
    activePluginKey = neighbor?.key || ''
  }
  if (!tabs.length) {
    pluginPanelOpen = false
    activePluginKey = ''
  }

  return {
    ...layout,
    tabs,
    activeKey: activePluginKey,
    activePluginKey,
    pluginPanelOpen,
  }
}

export function setTabTitle(layout: HostTabLayout, key: string, title: string): HostTabLayout {
  const id = trim(key)
  const nextTitle = trim(title)
  if (!id || !nextTitle) return layout
  let changed = false
  const tabs = layout.tabs.map((tab) => {
    if (tab.key !== id || tab.title === nextTitle) return tab
    changed = true
    return { ...tab, title: nextTitle }
  })
  return changed ? { ...layout, tabs } : layout
}

/** 页签级工作空间覆盖（远控等）：不改会话全局 WS_WORKSPACE_DEVICE。 */
export function setTabWorkspace(
  layout: HostTabLayout,
  key: string,
  workspace?: HostTabWorkspace,
): HostTabLayout {
  const id = trim(key)
  const device = trim(workspace?.workspaceDevice)
  if (!id || !device) return layout
  const label = trim(workspace?.workspaceDeviceLabel)
  let changed = false
  const tabs = layout.tabs.map((tab) => {
    if (tab.key !== id) return tab
    if (tab.workspaceDevice === device && (tab.workspaceDeviceLabel || '') === label) return tab
    changed = true
    return {
      ...tab,
      workspaceDevice: device,
      ...(label ? { workspaceDeviceLabel: label } : { workspaceDeviceLabel: undefined }),
    }
  })
  return changed ? { ...layout, tabs } : layout
}

/** + 新建插件页签实例。 */
export function addTab(
  layout: HostTabLayout,
  type: HostTabType,
  key?: string,
  title?: string,
  opts?: ActivateTabOpts & HostTabWorkspace,
): HostTabLayout {
  const tab = createTab(layout.tabs, type, key, title, opts)
  const tabs = [...layout.tabs, tab]
  const expand = opts?.expand !== false
  if (!expand) {
    return {
      ...layout,
      tabs,
      activeKey: tab.key,
      activePluginKey: tab.key,
    }
  }
  return {
    ...layout,
    tabs,
    activeKey: tab.key,
    activePluginKey: tab.key,
    pluginPanelOpen: true,
  }
}

/** 按 typeId（及可选 device）找可复用页签。 */
function findReusableTab(
  tabs: HostTab[],
  typeId: string,
  device: string,
): HostTab | undefined {
  const id = trim(typeId)
  const d = trim(device)
  return [...tabs].reverse().find((tab) => {
    if (tab.typeId !== id) return false
    if (d) return trim(tab.workspaceDevice) === d
    return true
  })
}

/**
 * onPick：当前架子已有同类型（及同设备覆盖）则激活，否则新建。
 * expand:false 时只切/建页签，不展开右侧列。
 */
export function openOrFocusTab(
  layout: HostTabLayout,
  type: HostTabType,
  title?: string,
  opts?: ActivateTabOpts & HostTabWorkspace,
): { layout: HostTabLayout; created: boolean } {
  const label = trim(title)
  const device = trim(opts?.workspaceDevice)
  const hit = findReusableTab(layout.tabs, type.id, device)
  if (hit) {
    let next = activateTab(layout, hit.key, opts)
    if (label) next = setTabTitle(next, hit.key, label)
    if (device) next = setTabWorkspace(next, hit.key, opts)
    return { layout: next, created: false }
  }
  return {
    layout: addTab(layout, type, undefined, label || undefined, opts),
    created: true,
  }
}

/** 去掉不可用插件类型的页签。 */
export function pruneUnavailableTypes(
  layout: HostTabLayout,
  available: Set<string>,
): HostTabLayout {
  const tabs = layout.tabs.filter((tab) => available.has(tab.typeId))
  let next: HostTabLayout = layout
  if (tabs.length !== layout.tabs.length) {
    let activePluginKey = layout.activePluginKey
    let pluginPanelOpen = layout.pluginPanelOpen
    if (!tabs.some((tab) => tab.key === activePluginKey)) {
      activePluginKey = tabs[0]?.key || ''
      if (!activePluginKey) pluginPanelOpen = false
    }
    next = {
      ...layout,
      tabs,
      activeKey: activePluginKey,
      activePluginKey,
      pluginPanelOpen,
    }
  }
  return next
}

export function saveLayout(userId: string, layout: HostTabLayout): void {
  const user = trim(userId)
  if (!user) return
  try {
    const synced = syncActiveShelf(layout)
    localStorage.setItem(layoutStorageKey(user), JSON.stringify(synced))
  } catch {
    /* ignore quota */
  }
}
