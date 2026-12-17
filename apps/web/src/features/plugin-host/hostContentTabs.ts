/**
 * 宿主内容区页签：插件 views 目录与已打开的插件页签实例（按助手 bot 分架）。
 * 中间聊天列不走 tabs，只绑 layout.mainSessionId；插件运行上下文在渲染时按中间列注入。
 */

import type { PluginViewContribution } from '@/features/plugins/contributionHost'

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

const STORAGE_PREFIX = 'web.host.contentTabs'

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

/** 读取中间聊天列绑定的主会话 sid。 */
export function mainChatSessionId(layout: HostTabLayout): string {
  return trim(layout.mainSessionId)
}

/** 从工作副本抽出当前架子。 */
export function shelfOf(layout: HostTabLayout): BotTabShelf {
  return {
    tabs: layout.tabs,
    activePluginKey: layout.activePluginKey,
    pluginPanelOpen: layout.pluginPanelOpen,
  }
}

/** 把架子写回 tabsByBot[botId]（不改工作副本）。 */
export function writeShelf(
  layout: HostTabLayout,
  botId: string,
  shelf: BotTabShelf,
): HostTabLayout {
  const id = trim(botId)
  if (!id) return layout
  return {
    ...layout,
    tabsByBot: {
      ...layout.tabsByBot,
      [id]: {
        tabs: shelf.tabs,
        activePluginKey: shelf.activePluginKey,
        pluginPanelOpen: shelf.pluginPanelOpen,
      },
    },
  }
}

/** 把工作副本同步进 tabsByBot[activeBotId]，刷新落盘前调用。 */
export function syncActiveShelf(layout: HostTabLayout): HostTabLayout {
  const id = trim(layout.activeBotId)
  if (!id) return layout
  return writeShelf(layout, id, shelfOf(layout))
}

function applyShelf(layout: HostTabLayout, shelf: BotTabShelf): HostTabLayout {
  let activePluginKey = trim(shelf.activePluginKey)
  if (!shelf.tabs.some((tab) => tab.key === activePluginKey)) {
    activePluginKey = shelf.tabs[0]?.key || ''
  }
  const pluginPanelOpen = shelf.tabs.length ? !!shelf.pluginPanelOpen : false
  return {
    ...layout,
    tabs: shelf.tabs,
    activePluginKey,
    pluginPanelOpen,
    activeKey: pluginPanelOpen ? activePluginKey : '',
  }
}

/**
 * 切助手换架：当前架子存进 tabsByBot[activeBotId]，再灌入目标 bot 的架子。
 * nextBotId 为空则清空工作副本（无助手）。
 */
export function switchBotTabs(layout: HostTabLayout, nextBotId: string): HostTabLayout {
  const nextId = trim(nextBotId)
  const prevId = trim(layout.activeBotId)
  if (prevId === nextId) return layout

  let next = layout
  if (prevId) {
    next = writeShelf(next, prevId, shelfOf(next))
  }
  const shelf = nextId
    ? next.tabsByBot[nextId] || EMPTY_SHELF
    : EMPTY_SHELF
  next = applyShelf(next, shelf)
  next = { ...next, activeBotId: nextId }
  if (nextId) {
    next = writeShelf(next, nextId, shelfOf(next))
  }
  return next
}

/**
 * 写入主会话 sid；若 botId 与当前架子不同则换架。
 * botId 可空：只改会话、不换架（列表尚未解析出助手时）。
 */
export function bindMainChatSession(
  layout: HostTabLayout,
  sessionId: string,
  botId?: string,
): HostTabLayout {
  const sid = trim(sessionId)
  if (!sid) return layout
  const nextBot = trim(botId)
  let next = layout
  if (nextBot) {
    const curBot = trim(next.activeBotId)
    if (!curBot) {
      // 旧全局页签迁入当前 bot：工作副本已有 tabs，标上 activeBotId 并落架。
      next = writeShelf({ ...next, activeBotId: nextBot }, nextBot, shelfOf(next))
    } else if (curBot !== nextBot) {
      next = switchBotTabs(next, nextBot)
    }
  }
  if (trim(next.mainSessionId) !== sid) {
    next = { ...next, mainSessionId: sid }
  }
  return next
}

/**
 * 旧全局布局（无 activeBotId）在解析出 bot 后迁入该架子。
 * 已有 activeBotId 时只对齐架子（必要时换架）。
 */
export function adoptBotShelf(layout: HostTabLayout, botId: string): HostTabLayout {
  const id = trim(botId)
  if (!id) return layout
  const cur = trim(layout.activeBotId)
  if (cur === id) return syncActiveShelf(layout)
  if (!cur) {
    // 工作副本（旧全局 tabs）归入该 bot。
    let next = { ...layout, activeBotId: id }
    next = writeShelf(next, id, shelfOf(next))
    return next
  }
  return switchBotTabs(layout, id)
}

/** 从 tabsByBot 去掉已删除助手的架子；若删的是当前助手则清空工作副本。 */
export function dropBotShelf(layout: HostTabLayout, botId: string): HostTabLayout {
  const id = trim(botId)
  if (!id || !layout.tabsByBot[id]) {
    if (trim(layout.activeBotId) === id) {
      return applyShelf({ ...layout, activeBotId: '' }, EMPTY_SHELF)
    }
    return layout
  }
  const tabsByBot = { ...layout.tabsByBot }
  delete tabsByBot[id]
  if (trim(layout.activeBotId) === id) {
    return applyShelf({ ...layout, activeBotId: '', tabsByBot }, EMPTY_SHELF)
  }
  return { ...layout, tabsByBot }
}

/** 当前架子 ∪ 其它架子里已访问过的页签（跨 bot 常驻 iframe）。 */
export function tabsForMount(
  layout: HostTabLayout,
  visitedKeys: ReadonlySet<string>,
): HostTab[] {
  const byKey = new Map<string, HostTab>()
  for (const tab of layout.tabs) {
    byKey.set(tab.key, tab)
  }
  for (const shelf of Object.values(layout.tabsByBot || {})) {
    for (const tab of shelf.tabs || []) {
      if (!visitedKeys.has(tab.key)) continue
      if (!byKey.has(tab.key)) byKey.set(tab.key, tab)
    }
  }
  return [...byKey.values()]
}

/** 清空主会话：进入「尚未建会话」草稿，等首条提示词再落库；架子仍挂在原 activeBotId。 */
export function unbindMainChatSession(layout: HostTabLayout): HostTabLayout {
  if (!trim(layout.mainSessionId)) return layout
  return { ...layout, mainSessionId: '' }
}

/** 切换右侧插件列展开/收起。收起时保留 activePluginKey 以便再次展开恢复。 */
export function togglePluginPanel(layout: HostTabLayout): HostTabLayout {
  const open = !layout.pluginPanelOpen
  const activeKey = open ? layout.activePluginKey : ''
  return { ...layout, pluginPanelOpen: open, activeKey }
}

/** 收起列外观：有页签且未关回图标为缩略窗，否则为小电脑图标。 */
export function pluginCollapsedChrome(
  tabCount: number,
  collapsedToIcon: boolean,
): 'thumb' | 'icon' {
  if (tabCount > 0 && !collapsedToIcon) return 'thumb'
  return 'icon'
}

/**
 * 按宿主行宽夹紧插件列：下限 MIN_PLUGIN_PANEL_WIDTH，
 * 上限 = 行宽 - 会话列最小宽 - 分隔条，保证中间聊天列不被挤没。
 */
function clampPluginPanelWidth(width: number, rowWidth: number): number {
  const upper = Math.max(
    MIN_PLUGIN_PANEL_WIDTH,
    Math.floor(rowWidth) - MIN_CHAT_COLUMN_WIDTH - HOST_COLUMN_RESIZER_WIDTH,
  )
  return Math.min(upper, Math.max(MIN_PLUGIN_PANEL_WIDTH, Math.round(width)))
}

/**
 * 按壳宽夹紧左侧栏：软上限 MAX_SIDEBAR_WIDTH，
 * 并预留中间聊天列最小宽与右侧插件列占用（展开时至少 MIN_PLUGIN + 分隔条）。
 */
function clampSidebarWidth(
  width: number,
  shellWidth: number,
  pluginOccupied: number,
): number {
  const reserved =
    MIN_CHAT_COLUMN_WIDTH +
    HOST_COLUMN_RESIZER_WIDTH +
    Math.max(0, Math.floor(pluginOccupied))
  const upper = Math.min(
    MAX_SIDEBAR_WIDTH,
    Math.max(MIN_SIDEBAR_WIDTH, Math.floor(shellWidth) - reserved),
  )
  return Math.min(upper, Math.max(MIN_SIDEBAR_WIDTH, Math.round(width)))
}

/** 写入插件列宽度（持久化只保下限；实时上限由拖拽 / 窗口 clamp 决定）。 */
export function setPluginPanelWidth(layout: HostTabLayout, width: number): HostTabLayout {
  const clamped = Math.max(MIN_PLUGIN_PANEL_WIDTH, Math.round(width))
  if (layout.pluginPanelWidth === clamped) return layout
  return { ...layout, pluginPanelWidth: clamped }
}

/** 写入左侧栏宽度（持久化只保下限与软上限）。 */
export function setSidebarWidth(layout: HostTabLayout, width: number): HostTabLayout {
  const clamped = Math.min(
    MAX_SIDEBAR_WIDTH,
    Math.max(MIN_SIDEBAR_WIDTH, Math.round(width)),
  )
  if (layout.sidebarWidth === clamped) return layout
  return { ...layout, sidebarWidth: clamped }
}

/**
 * 窗口 / 缩放变化后，按当前壳宽与宿主行宽同时夹紧左右两列并写回 layout。
 * pluginOccupied 为右侧已占宽（含分隔条）；未展开时传 0。
 */
export function clampLayoutColumns(
  layout: HostTabLayout,
  shellWidth: number,
  rowWidth: number,
  pluginOccupied: number,
): HostTabLayout {
  const sidebarWidth = clampSidebarWidth(layout.sidebarWidth, shellWidth, pluginOccupied)
  const pluginPanelWidth = layout.pluginPanelOpen
    ? clampPluginPanelWidth(layout.pluginPanelWidth, rowWidth)
    : layout.pluginPanelWidth
  if (
    sidebarWidth === layout.sidebarWidth &&
    pluginPanelWidth === layout.pluginPanelWidth
  ) {
    return layout
  }
  return { ...layout, sidebarWidth, pluginPanelWidth }
}

function layoutStorageKey(userId: string): string {
  return STORAGE_PREFIX + '.' + trim(userId)
}

function parseTabRow(row: unknown, dedupe?: Set<string>): HostTab | null {
  if (!row || typeof row !== 'object') return null
  const item = row as Record<string, unknown>
  const key = trim(item.key)
  const typeId = trim(item.typeId)
  if (!key || !typeId) return null
  const device = trim(item.workspaceDevice)
  const label = trim(item.workspaceDeviceLabel)
  if (dedupe) {
    const dedupeKey = typeId + '\0' + device
    if (dedupe.has(dedupeKey)) return null
    dedupe.add(dedupeKey)
  }
  return {
    key,
    typeId,
    title: trim(item.title) || typeId,
    closable: true,
    ...(device ? { workspaceDevice: device } : {}),
    ...(device && label ? { workspaceDeviceLabel: label } : {}),
  }
}

function parseShelf(raw: unknown, dedupeLegacy: boolean): BotTabShelf | null {
  if (!raw || typeof raw !== 'object') return null
  const rec = raw as Record<string, unknown>
  if (!Array.isArray(rec.tabs)) return null
  const dedupe = dedupeLegacy ? new Set<string>() : undefined
  const tabs: HostTab[] = []
  for (const row of rec.tabs) {
    const tab = parseTabRow(row, dedupe)
    if (tab) tabs.push(tab)
  }
  let activePluginKey = trim(rec.activePluginKey)
  if (!tabs.some((tab) => tab.key === activePluginKey)) {
    activePluginKey = tabs[0]?.key || ''
  }
  let pluginPanelOpen =
    typeof rec.pluginPanelOpen === 'boolean' ? rec.pluginPanelOpen : !!activePluginKey
  if (!tabs.length) pluginPanelOpen = false
  return { tabs, activePluginKey, pluginPanelOpen }
}

/**
 * 解析持久化布局。
 * 旧版 tab.sessionId / pluginPanelOpenBySession 忽略或折叠；无 tabsByBot 时工作副本保留全局 tabs，待宿主迁入 bot。
 */
export function parseLayout(raw: unknown): HostTabLayout | null {
  if (!raw || typeof raw !== 'object') return null
  const rec = raw as Record<string, unknown>
  if (!Array.isArray(rec.tabs)) return null

  // 旧全局 tabs：同 type+device 去重。新 tabsByBot 已按 bot 隔离，工作副本不再去重跨 bot。
  const working = parseShelf(
    {
      tabs: rec.tabs,
      activePluginKey: rec.activePluginKey,
      pluginPanelOpen: rec.pluginPanelOpen,
    },
    true,
  )
  if (!working) return null

  let pluginPanelOpen = working.pluginPanelOpen
  // 旧按会话开合：任一会话曾打开则视为打开。
  if (rec.pluginPanelOpenBySession && typeof rec.pluginPanelOpenBySession === 'object') {
    for (const open of Object.values(rec.pluginPanelOpenBySession)) {
      if (open === true) {
        pluginPanelOpen = true
        break
      }
    }
  }

  const tabsByBot: Record<string, BotTabShelf> = {}
  if (rec.tabsByBot && typeof rec.tabsByBot === 'object') {
    for (const [botId, shelfRaw] of Object.entries(rec.tabsByBot as Record<string, unknown>)) {
      const id = trim(botId)
      if (!id) continue
      const shelf = parseShelf(shelfRaw, false)
      if (shelf) tabsByBot[id] = shelf
    }
  }

  const activeBotId = trim(rec.activeBotId)
  let tabs = working.tabs
  let activePluginKey = working.activePluginKey
  let panelOpen = pluginPanelOpen
  if (activeBotId && tabsByBot[activeBotId]) {
    const shelf = tabsByBot[activeBotId]
    tabs = shelf.tabs
    activePluginKey = shelf.activePluginKey
    panelOpen = shelf.pluginPanelOpen
  } else if (activeBotId && !tabsByBot[activeBotId] && tabs.length) {
    // 工作副本有页签但架子缺项：补齐。
    tabsByBot[activeBotId] = {
      tabs,
      activePluginKey,
      pluginPanelOpen: panelOpen,
    }
  }

  const activeKey =
    panelOpen && activePluginKey && trim(rec.activeKey) === activePluginKey
      ? activePluginKey
      : ''

  const rawWidth = Number(rec.pluginPanelWidth)
  const pluginPanelWidth =
    Number.isFinite(rawWidth) && rawWidth > 0
      ? Math.max(MIN_PLUGIN_PANEL_WIDTH, rawWidth)
      : DEFAULT_PLUGIN_PANEL_WIDTH

  const rawSidebar = Number(rec.sidebarWidth)
  const sidebarWidth =
    Number.isFinite(rawSidebar) && rawSidebar > 0
      ? Math.min(MAX_SIDEBAR_WIDTH, Math.max(MIN_SIDEBAR_WIDTH, rawSidebar))
      : DEFAULT_SIDEBAR_WIDTH

  return {
    tabs,
    activeKey,
    mainSessionId: trim(rec.mainSessionId),
    activeBotId,
    tabsByBot,
    activePluginKey,
    pluginPanelOpen: panelOpen,
    pluginPanelWidth,
    sidebarWidth,
  }
}

export function loadLayout(userId: string): HostTabLayout | null {
  const user = trim(userId)
  if (!user) return null
  try {
    const raw = localStorage.getItem(layoutStorageKey(user))
    if (!raw) return null
    return parseLayout(JSON.parse(raw) as unknown)
  } catch {
    return null
  }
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
