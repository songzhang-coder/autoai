import { describe, expect, it } from 'bun:test'
import {
  DEFAULT_PLUGIN_PANEL_WIDTH,
  DEFAULT_SIDEBAR_WIDTH,
  MAX_SIDEBAR_WIDTH,
  MIN_PLUGIN_PANEL_WIDTH,
  MIN_SIDEBAR_WIDTH,
} from './hostContentTabs'
import {
  layoutStorageKey,
  loadLayout,
  parseLayout,
  parseShelf,
  parseTabRow,
} from './hostContentTabsStorage'

describe('hostContentTabsStorage', () => {
  it('parses a single tab row with defaults and workspace override', () => {
    expect(parseTabRow(null)).toBeNull()
    expect(parseTabRow({ key: ' ', typeId: 't' })).toBeNull()
    const tab = parseTabRow({
      key: ' k1 ',
      typeId: ' builtin:x ',
      title: ' ',
      workspaceDevice: ' dev-1 ',
      workspaceDeviceLabel: ' 开发机 ',
    })
    expect(tab).toEqual({
      key: 'k1',
      typeId: 'builtin:x',
      title: 'builtin:x',
      closable: true,
      workspaceDevice: 'dev-1',
      workspaceDeviceLabel: '开发机',
    })
    const dedupe = new Set<string>()
    expect(parseTabRow({ key: 'a', typeId: 't', workspaceDevice: 'd' }, dedupe)).not.toBeNull()
    expect(parseTabRow({ key: 'b', typeId: 't', workspaceDevice: 'd' }, dedupe)).toBeNull()
  })

  it('parses a shelf and fixes active plugin key', () => {
    expect(parseShelf(null, false)).toBeNull()
    expect(parseShelf({ tabs: 'no' }, false)).toBeNull()
    expect(parseShelf({ tabs: [] }, false)).toEqual({ tabs: [], activePluginKey: '', pluginPanelOpen: false })
    const shelf = parseShelf(
      {
        tabs: [
          { key: 'a', typeId: 't1' },
          { key: 'b', typeId: 't2' },
        ],
        activePluginKey: 'missing',
        pluginPanelOpen: true,
      },
      false,
    )
    expect(shelf?.tabs.map((row) => row.key)).toEqual(['a', 'b'])
    expect(shelf?.activePluginKey).toBe('a')
    expect(shelf?.pluginPanelOpen).toBe(true)
  })

  it('parses layouts with legacy dedupe, bot shelves and width clamps', () => {
    expect(parseLayout(null)).toBeNull()
    expect(parseLayout({ tabs: 'no' })).toBeNull()
    const layout = parseLayout({
      tabs: [
        { key: 'a', typeId: 't1', workspaceDevice: 'd' },
        { key: 'b', typeId: 't1', workspaceDevice: 'd' },
        { key: 'c', typeId: 't2' },
      ],
      activePluginKey: 'c',
      activeKey: 'bot-tab',
      mainSessionId: ' s1 ',
      activeBotId: ' bot-1 ',
      tabsByBot: {
        'bot-1': {
          tabs: [{ key: 'bot-tab', typeId: 'plugin' }],
          activePluginKey: 'bot-tab',
          pluginPanelOpen: true,
        },
        ' ': { tabs: [{ key: 'ignored', typeId: 'x' }] },
      },
      pluginPanelWidth: 100,
      sidebarWidth: 9999,
    })
    expect(layout).not.toBeNull()
    expect(layout?.tabs.map((row) => row.key)).toEqual(['bot-tab'])
    expect(layout?.activeKey).toBe('bot-tab')
    expect(layout?.mainSessionId).toBe('s1')
    expect(layout?.activeBotId).toBe('bot-1')
    expect(layout?.tabsByBot['bot-1']?.tabs[0].key).toBe('bot-tab')
    expect(layout?.pluginPanelWidth).toBe(MIN_PLUGIN_PANEL_WIDTH)
    expect(layout?.sidebarWidth).toBe(MAX_SIDEBAR_WIDTH)

    const defaults = parseLayout({ tabs: [] })
    expect(defaults?.pluginPanelWidth).toBe(DEFAULT_PLUGIN_PANEL_WIDTH)
    expect(defaults?.sidebarWidth).toBe(DEFAULT_SIDEBAR_WIDTH)

    const clamped = parseLayout({ tabs: [], sidebarWidth: 1, pluginPanelWidth: Number.NaN })
    expect(clamped?.sidebarWidth).toBe(MIN_SIDEBAR_WIDTH)
    expect(clamped?.pluginPanelWidth).toBe(DEFAULT_PLUGIN_PANEL_WIDTH)
  })

  it('loads layouts through the per-user storage key', () => {
    const store = new Map<string, string>()
    const fake = {
      getItem: (key: string) => store.get(key) ?? null,
      setItem: (key: string, value: string) => void store.set(key, value),
      removeItem: (key: string) => void store.delete(key),
    }
    Object.defineProperty(globalThis, 'localStorage', { value: fake, configurable: true })
    try {
      expect(layoutStorageKey(' u1 ')).toBe('web.host.contentTabs.u1')
      expect(loadLayout('')).toBeNull()
      expect(loadLayout('u1')).toBeNull()
      store.set('web.host.contentTabs.u1', '{bad')
      expect(loadLayout('u1')).toBeNull()
      store.set(
        'web.host.contentTabs.u1',
        JSON.stringify({ tabs: [{ key: 'tab-1', typeId: 'builtin:demo' }] }),
      )
      const loaded = loadLayout('u1')
      expect(loaded?.tabs.map((row) => row.key)).toEqual(['tab-1'])
    } finally {
      delete (globalThis as { localStorage?: unknown }).localStorage
    }
  })
})
