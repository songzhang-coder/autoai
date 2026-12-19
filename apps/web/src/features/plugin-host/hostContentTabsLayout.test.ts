import { describe, expect, it } from 'bun:test'
import { EMPTY_LAYOUT } from './hostContentTabs'
import {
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
import type { BotTabShelf, HostTab } from './hostContentTabs'

const tab = (key: string, typeId = 'plugin'): HostTab => ({ key, typeId, title: key, closable: true })
const shelf = (keys: string[]): BotTabShelf => ({ tabs: keys.map((k) => tab(k)), activePluginKey: keys[0] || '', pluginPanelOpen: !!keys.length })
const base = () => ({
  ...EMPTY_LAYOUT,
  tabs: [tab('t1')],
  activePluginKey: 't1',
  pluginPanelOpen: true,
  activeKey: 't1',
  mainSessionId: 's1',
  activeBotId: 'bot-1',
  tabsByBot: { 'bot-1': shelf(['t1']), 'bot-2': shelf(['t2', 't3']) },
})

describe('hostContentTabsLayout', () => {
  it('reads and writes shelves immutably', () => {
    const layout = base()
    expect(mainChatSessionId(layout)).toBe('s1')
    expect(shelfOf(layout).tabs.map((row) => row.key)).toEqual(['t1'])
    const written = writeShelf(layout, ' bot-3 ', shelf(['x']))
    expect(written.tabsByBot['bot-3'].tabs[0].key).toBe('x')
    expect(written).not.toBe(layout)
    expect(writeShelf(layout, '  ', shelf(['x']))).toBe(layout)
    const synced = syncActiveShelf(layout)
    expect(synced.tabsByBot['bot-1'].tabs[0].key).toBe('t1')
    const noActiveBot = { ...layout, activeBotId: '' }
    expect(syncActiveShelf(noActiveBot)).toBe(noActiveBot)
  })

  it('switches bot shelves and applies target shelf', () => {
    const layout = base()
    expect(switchBotTabs(layout, 'bot-1')).toBe(layout)
    const switched = switchBotTabs(layout, 'bot-2')
    expect(switched.activeBotId).toBe('bot-2')
    expect(switched.tabs.map((row) => row.key)).toEqual(['t2', 't3'])
    expect(switched.activePluginKey).toBe('t2')
    const cleared = switchBotTabs(layout, '')
    expect(cleared.activeBotId).toBe('')
    expect(cleared.tabs).toEqual([])
    expect(cleared.activeKey).toBe('')
  })

  it('binds main chat session and adopts/drops bot shelves', () => {
    const layout = base()
    expect(bindMainChatSession(layout, '  ')).toBe(layout)
    expect(bindMainChatSession(layout, 's1')).toBe(layout)
    const bound = bindMainChatSession(layout, ' s2 ', 'bot-1')
    expect(bound.mainSessionId).toBe('s2')
    const switched = bindMainChatSession(layout, 's2', 'bot-2')
    expect(switched.activeBotId).toBe('bot-2')
    expect(switched.mainSessionId).toBe('s2')

    const legacy = { ...layout, activeBotId: '', tabsByBot: {} }
    const adopted = adoptBotShelf(legacy, 'bot-9')
    expect(adopted.activeBotId).toBe('bot-9')
    expect(adopted.tabsByBot['bot-9'].tabs[0].key).toBe('t1')
    expect(adoptBotShelf(layout, 'bot-1')).not.toBe(layout)
    expect(adoptBotShelf(layout, '  ')).toBe(layout)

    const dropped = dropBotShelf(layout, 'bot-2')
    expect(dropped.tabsByBot['bot-2']).toBeUndefined()
    expect(dropped.activeBotId).toBe('bot-1')
    const droppedActive = dropBotShelf(layout, 'bot-1')
    expect(droppedActive.activeBotId).toBe('')
    expect(droppedActive.tabs).toEqual([])
    expect(dropBotShelf(layout, 'missing')).toBe(layout)
  })

  it('mounts visited tabs across shelves and toggles panel/session', () => {
    const mounted = tabsForMount(base(), new Set(['t1', 't2', 'other']))
    expect(mounted.map((row) => row.key)).toEqual(['t1', 't2'])
    expect(tabsForMount(base(), new Set())).toEqual([tab('t1')])
    const toggled = togglePluginPanel(base())
    expect(toggled.pluginPanelOpen).toBe(false)
    expect(toggled.activeKey).toBe('')
    expect(togglePluginPanel(toggled).pluginPanelOpen).toBe(true)
    expect(unbindMainChatSession(base()).mainSessionId).toBe('')
    expect(unbindMainChatSession({ ...base(), mainSessionId: '' })).toEqual({ ...base(), mainSessionId: '' })
    expect(pluginCollapsedChrome(1, false)).toBe('thumb')
    expect(pluginCollapsedChrome(0, false)).toBe('icon')
    expect(pluginCollapsedChrome(3, true)).toBe('icon')
  })

  it('clamps widths and persists only valid sizes', () => {
    const p1 = setPluginPanelWidth(base(), 10)
    expect(p1.pluginPanelWidth).toBeGreaterThanOrEqual(320)
    expect(setPluginPanelWidth(p1, p1.pluginPanelWidth)).toBe(p1)
    const s1 = setSidebarWidth(base(), 99999)
    expect(s1.sidebarWidth).toBe(52)
    expect(setSidebarWidth(s1, s1.sidebarWidth)).toBe(s1)
    const wide = { ...base(), pluginPanelWidth: 5000, sidebarWidth: 9999 }
    const clamped = clampLayoutColumns(wide, 1200, 1600, 500)
    expect(clamped.pluginPanelWidth).toBeLessThan(5000)
    expect(clamped.sidebarWidth).toBeLessThanOrEqual(52)
    // Already-clamped layout returns same object.
    const stable = clampLayoutColumns({ ...base(), pluginPanelWidth: 520, sidebarWidth: 52 }, 2000, 2000, 0)
    expect(stable).toBe(stable)
  })
})
