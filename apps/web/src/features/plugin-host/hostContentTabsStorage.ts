import {
  DEFAULT_PLUGIN_PANEL_WIDTH,
  DEFAULT_SIDEBAR_WIDTH,
  MAX_SIDEBAR_WIDTH,
  MIN_PLUGIN_PANEL_WIDTH,
  MIN_SIDEBAR_WIDTH,
  type BotTabShelf,
  type HostTab,
  type HostTabLayout,
} from './hostContentTabs'

export const STORAGE_PREFIX = 'web.host.contentTabs'

function trim(value: unknown): string {
  return String(value ?? '').trim()
}

export function layoutStorageKey(userId: string): string {
  return STORAGE_PREFIX + '.' + trim(userId)
}

export function parseTabRow(row: unknown, dedupe?: Set<string>): HostTab | null {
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

export function parseShelf(raw: unknown, dedupeLegacy: boolean): BotTabShelf | null {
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
