import {
  EMPTY_SHELF,
  HOST_COLUMN_RESIZER_WIDTH,
  MAX_SIDEBAR_WIDTH,
  MIN_CHAT_COLUMN_WIDTH,
  MIN_PLUGIN_PANEL_WIDTH,
  MIN_SIDEBAR_WIDTH,
  type BotTabShelf,
  type HostTab,
  type HostTabLayout,
} from './hostContentTabs'

function trim(value: unknown): string {
  return String(value ?? '').trim()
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

