import { describe, expect, it } from 'bun:test'
import type { PluginViewContribution } from '@/features/plugins/contributionHost'
import {
  EMPTY_LAYOUT,
  addTab,
  adoptBotShelf,
  bindMainChatSession,
  DEFAULT_TAB_ICON,
  catalogFromViews,
  closeTab,
  pluginCollapsedChrome,
  createTab,
  nextInstanceTitle,
  findTabType,
  openOrFocusTab,
  parseLayout,
  pruneUnavailableTypes,
  setTabTitle,
  switchBotTabs,
  syncActiveShelf,
  tabsForMount,
  unbindMainChatSession,
  viewTypeId,
  type HostTabLayout,
} from './hostContentTabs'

const cliType = { id: 'deploy:cli', title: '命令行' }
const gitType = { id: 'git:ops', title: 'Git' }

/** 三段式布局测试用空布局快照。 */
const emptyLayout = (): HostTabLayout => ({ ...EMPTY_LAYOUT })

function view(partial: Partial<PluginViewContribution> & { plugin: string; id: string }): PluginViewContribution {
  return {
    pluginId: partial.pluginId || partial.plugin,
    title: partial.title || partial.id,
    order: partial.order || 0,
    content: {},
    ...partial,
  }
}

describe('catalogFromViews', () => {
  it('lists plugin views by order', () => {
    const catalog = catalogFromViews([
      view({ plugin: 'git', id: 'ops', title: 'Git', order: 20 }),
      view({ plugin: 'deploy', id: 'cli', title: '命令行', order: 10 }),
    ])
    expect(catalog.map((row) => row.id)).toEqual(['deploy:cli', 'git:ops'])
    expect(catalog[0].title).toBe('命令行')
  })

  it('uses the declared view icon, default otherwise', () => {
    const catalog = catalogFromViews([
      view({ plugin: 'git', id: 'ops', title: 'Git', order: 20 }),
      view({ plugin: 'deploy', id: 'cli', title: '命令行', order: 10, icon: 'terminal' }),
    ])
    expect(catalog.map((row) => row.icon)).toEqual(['terminal', DEFAULT_TAB_ICON])
  })
})

describe('nextInstanceTitle', () => {
  it('numbers later instances', () => {
    const first = createTab([], cliType, 'k1')
    expect(first.title).toBe('命令行')
    expect(nextInstanceTitle([first], cliType.id, '命令行')).toBe('命令行 2')
    const second = createTab([first], cliType, 'k2')
    expect(second.title).toBe('命令行 2')
    expect(createTab([first, second], gitType, 'k3').title).toBe('Git')
  })

  it('uses a passed-in title as-is when unique', () => {
    const first = createTab([], gitType, 'k1', 'auto_a')
    expect(first.title).toBe('auto_a')
    const second = createTab([first], gitType, 'k2', 'auto_a')
    expect(second.title).toBe('auto_a 2')
  })
})

describe('addTab / closeTab', () => {
  it('adds and activates the new tab', () => {
    const next = addTab(emptyLayout(), cliType, 'k1')
    expect(next.activeKey).toBe('k1')
    expect(next.tabs).toHaveLength(1)
    const two = addTab(next, gitType, 'k2')
    expect(two.activeKey).toBe('k2')
    expect(two.tabs.map((tab) => tab.typeId)).toEqual(['deploy:cli', 'git:ops'])
  })

  it('closes and activates a neighbor', () => {
    const layout = addTab(addTab(emptyLayout(), cliType, 'k1'), gitType, 'k2')
    const after = closeTab(layout, 'k2')
    expect(after.tabs.map((tab) => tab.key)).toEqual(['k1'])
    expect(after.activeKey).toBe('k1')
    const empty = closeTab(after, 'k1')
    expect(empty.tabs).toEqual([])
    expect(empty.activePluginKey).toBe('')
  })
})

describe('pluginCollapsedChrome', () => {
  it('shows the thumbnail while tabs remain and the user has not closed to icon', () => {
    expect(pluginCollapsedChrome(1, false)).toBe('thumb')
  })

  it('returns to the desktop icon after closing the thumbnail', () => {
    expect(pluginCollapsedChrome(1, true)).toBe('icon')
    expect(pluginCollapsedChrome(0, false)).toBe('icon')
  })
})

describe('findTabType', () => {
  it('resolves session-detail/changes/voice-call:<id> to builtin catalog entries', () => {
    const catalog = [
      { id: 'builtin:session-detail', title: '执行', icon: 'debug-console' },
      { id: 'builtin:session-changes', title: '变更', icon: 'diff' },
      { id: 'builtin:voice-call', title: '通话', icon: 'call-outgoing' },
      gitType,
    ]
    expect(findTabType(catalog, 'builtin:session-detail:abc')?.id).toBe(
      'builtin:session-detail',
    )
    expect(findTabType(catalog, 'builtin:session-changes:s1')?.id).toBe(
      'builtin:session-changes',
    )
    expect(findTabType(catalog, 'builtin:voice-call:s1')?.id).toBe('builtin:voice-call')
    expect(findTabType(catalog, 'git:ops')?.id).toBe('git:ops')
    expect(findTabType(catalog, 'missing')).toBeUndefined()
  })
})

describe('openOrFocusTab', () => {
  it('reuses same type within the current shelf', () => {
    const opened = addTab(emptyLayout(), gitType, 'g1')
    const again = openOrFocusTab(opened, gitType)
    expect(again.created).toBe(false)
    expect(again.layout.activeKey).toBe('g1')
    expect(again.layout.tabs).toHaveLength(1)
  })

  it('keeps one execution tab per session id', () => {
    const typeA = { id: 'builtin:session-detail:s1', title: '执行', icon: 'debug-console' }
    const typeB = { id: 'builtin:session-detail:s2', title: '长任务', icon: 'debug-console' }
    const first = openOrFocusTab(emptyLayout(), typeA, '执行')
    expect(first.created).toBe(true)
    const again = openOrFocusTab(first.layout, typeA, '执行')
    expect(again.created).toBe(false)
    expect(again.layout.tabs).toHaveLength(1)
    const second = openOrFocusTab(again.layout, typeB, '长任务')
    expect(second.created).toBe(true)
    expect(second.layout.tabs.map((tab) => tab.typeId)).toEqual([
      'builtin:session-detail:s1',
      'builtin:session-detail:s2',
    ])
  })

  it('reuses across former session boundaries', () => {
    const opened = addTab(emptyLayout(), gitType, 'g1')
    const again = openOrFocusTab(opened, gitType, undefined)
    expect(again.created).toBe(false)
    expect(again.layout.tabs).toHaveLength(1)
  })

  it('updates the reused tab title to the passed-in label', () => {
    const opened = addTab(emptyLayout(), gitType, 'g1')
    const again = openOrFocusTab(opened, gitType, 'auto_a')
    expect(again.created).toBe(false)
    expect(again.layout.tabs[0].title).toBe('auto_a')
  })

  it('expand:false keeps panel collapsed while switching activePluginKey', () => {
    let layout = addTab(emptyLayout(), gitType, 'g1')
    layout = { ...layout, pluginPanelOpen: false }
    const again = openOrFocusTab(layout, cliType, '命令行', { expand: false })
    expect(again.created).toBe(true)
    expect(again.layout.activePluginKey).not.toBe('g1')
    expect(again.layout.pluginPanelOpen).toBe(false)
  })

  it('expand:false reuses an existing tab without expanding', () => {
    let layout = addTab(emptyLayout(), gitType, 'g1')
    layout = addTab(layout, cliType, 'c1')
    layout = { ...layout, pluginPanelOpen: false, activePluginKey: 'g1', activeKey: 'g1' }
    const again = openOrFocusTab(layout, cliType, undefined, { expand: false })
    expect(again.created).toBe(false)
    expect(again.layout.activePluginKey).toBe('c1')
    expect(again.layout.pluginPanelOpen).toBe(false)
  })

  it('applies workspaceDevice override when reusing a tab of same device', () => {
    const opened = addTab(emptyLayout(), gitType, 'g1', undefined, {
      workspaceDevice: 'rt-mac',
      workspaceDeviceLabel: 'mac',
    })
    const again = openOrFocusTab(opened, gitType, '远控 · mac', {
      workspaceDevice: 'rt-mac',
      workspaceDeviceLabel: 'mac',
    })
    expect(again.created).toBe(false)
    expect(again.layout.tabs[0].workspaceDevice).toBe('rt-mac')
    expect(again.layout.tabs[0].workspaceDeviceLabel).toBe('mac')
    expect(again.layout.tabs[0].title).toBe('远控 · mac')
  })

  it('creates a second tab for the same type with a different device', () => {
    const opened = addTab(emptyLayout(), gitType, 'g1', undefined, {
      workspaceDevice: 'rt-mac',
    })
    const again = openOrFocusTab(opened, gitType, '远控 · linux', {
      workspaceDevice: 'rt-linux',
      workspaceDeviceLabel: 'linux',
    })
    expect(again.created).toBe(true)
    expect(again.layout.tabs).toHaveLength(2)
  })

  it('keeps the main chat session when a plugin tab opens', () => {
    const opened = { ...addTab(emptyLayout(), gitType, 'g1'), mainSessionId: 'assistant-1' }
    const again = openOrFocusTab(opened, cliType, '命令行')
    expect(again.layout.mainSessionId).toBe('assistant-1')
  })
})

describe('setTabTitle', () => {
  it('renames a tab in place', () => {
    const opened = addTab(emptyLayout(), gitType, 'g1')
    const next = setTabTitle(opened, 'g1', 'auto_a')
    expect(next.tabs[0].title).toBe('auto_a')
  })
})

describe('pruneUnavailableTypes', () => {
  it('drops tabs whose type is gone', () => {
    let layout = addTab(emptyLayout(), cliType, 'c1')
    layout = addTab(layout, gitType, 'g1')
    const pruned = pruneUnavailableTypes(layout, new Set([cliType.id]))
    expect(pruned.tabs.map((tab) => tab.typeId)).toEqual(['deploy:cli'])
    expect(pruned.activeKey).toBe('c1')
  })
})

describe('parseLayout', () => {
  it('rejects empty or malformed payloads', () => {
    expect(parseLayout(null)).toBeNull()
    expect(parseLayout({ tabs: 'x' })).toBeNull()
  })

  it('falls back activePluginKey to the first tab', () => {
    const layout = parseLayout({
      activePluginKey: 'missing',
      tabs: [{ key: 'a', typeId: 'deploy:cli', title: '命令行', sessionId: 's' }],
    })
    expect(layout?.activePluginKey).toBe('a')
    expect(layout?.tabs[0]).not.toHaveProperty('sessionId')
  })

  it('dedupes old per-session copies of the same type', () => {
    const layout = parseLayout({
      tabs: [
        { key: 'a', typeId: 'git:ops', title: 'Git', sessionId: 's1' },
        { key: 'b', typeId: 'git:ops', title: 'Git', sessionId: 's2' },
      ],
      pluginPanelOpenBySession: { s1: true, s2: false },
    })
    expect(layout?.tabs).toHaveLength(1)
    expect(layout?.tabs[0].key).toBe('a')
    expect(layout?.pluginPanelOpen).toBe(true)
  })
})

describe('viewTypeId', () => {
  it('joins plugin and view id', () => {
    expect(viewTypeId('git', 'ops')).toBe('git:ops')
  })
})

describe('unbindMainChatSession', () => {
  it('clears mainSessionId for a draft chat', () => {
    const layout = { ...emptyLayout(), mainSessionId: 'sess-1' }
    expect(unbindMainChatSession(layout).mainSessionId).toBe('')
    const empty = emptyLayout()
    expect(unbindMainChatSession(empty)).toBe(empty)
  })
})

describe('parseLayout', () => {
  it('reads persisted main session and drops leftover currentBotId', () => {
    const layout = parseLayout({
      tabs: [],
      currentBotId: 'bot-9',
      mainSessionId: 'sess-9',
    })
    expect(layout?.mainSessionId).toBe('sess-9')
    expect(layout && 'currentBotId' in layout).toBe(false)
    expect(layout?.activeBotId).toBe('')
  })

  it('restores tabsByBot shelf for activeBotId', () => {
    const layout = parseLayout({
      tabs: [{ key: 'stale', typeId: 'deploy:cli', title: '旧' }],
      activeBotId: 'bot-b',
      activePluginKey: 'stale',
      tabsByBot: {
        'bot-a': {
          tabs: [{ key: 'a1', typeId: 'deploy:cli', title: 'A命令行' }],
          activePluginKey: 'a1',
          pluginPanelOpen: true,
        },
        'bot-b': {
          tabs: [{ key: 'b1', typeId: 'git:ops', title: 'B Git' }],
          activePluginKey: 'b1',
          pluginPanelOpen: false,
        },
      },
      mainSessionId: 'sess-b',
    })
    expect(layout?.activeBotId).toBe('bot-b')
    expect(layout?.tabs.map((tab) => tab.key)).toEqual(['b1'])
    expect(layout?.activePluginKey).toBe('b1')
    expect(layout?.pluginPanelOpen).toBe(false)
    expect(layout?.tabsByBot['bot-a']?.tabs[0]?.key).toBe('a1')
  })
})

describe('bot-scoped shelves', () => {
  it('switches shelves and restores the previous bot tabs', () => {
    let layout = bindMainChatSession(emptyLayout(), 'sess-a', 'bot-a')
    layout = addTab(layout, cliType, 'a-cli')
    layout = syncActiveShelf(layout)
    expect(layout.activeBotId).toBe('bot-a')
    expect(layout.tabs.map((tab) => tab.typeId)).toEqual(['deploy:cli'])

    layout = bindMainChatSession(layout, 'sess-b', 'bot-b')
    expect(layout.activeBotId).toBe('bot-b')
    expect(layout.tabs).toEqual([])
    expect(layout.pluginPanelOpen).toBe(false)
    layout = addTab(layout, gitType, 'b-git')
    layout = syncActiveShelf(layout)

    layout = bindMainChatSession(layout, 'sess-a', 'bot-a')
    expect(layout.activeBotId).toBe('bot-a')
    expect(layout.tabs.map((tab) => tab.key)).toEqual(['a-cli'])
    expect(layout.activePluginKey).toBe('a-cli')
    expect(layout.pluginPanelOpen).toBe(true)
    expect(layout.tabsByBot['bot-b']?.tabs.map((tab) => tab.key)).toEqual(['b-git'])
  })

  it('adopts legacy global tabs into the current bot', () => {
    let layout = addTab(emptyLayout(), cliType, 'legacy')
    layout = { ...layout, mainSessionId: 'sess-a' }
    expect(layout.activeBotId).toBe('')
    layout = adoptBotShelf(layout, 'bot-a')
    expect(layout.activeBotId).toBe('bot-a')
    expect(layout.tabsByBot['bot-a']?.tabs.map((tab) => tab.key)).toEqual(['legacy'])
  })

  it('reuses openOrFocusTab only within the current shelf', () => {
    let layout = bindMainChatSession(emptyLayout(), 'sess-a', 'bot-a')
    layout = openOrFocusTab(layout, cliType, '命令行').layout
    layout = syncActiveShelf(layout)
    layout = switchBotTabs(layout, 'bot-b')
    const opened = openOrFocusTab(layout, cliType, '命令行')
    expect(opened.created).toBe(true)
    expect(opened.layout.tabs).toHaveLength(1)
    expect(opened.layout.tabsByBot['bot-a']?.tabs).toHaveLength(1)
  })

  it('keeps visited tabs from other bots for mounting', () => {
    let layout = bindMainChatSession(emptyLayout(), 'sess-a', 'bot-a')
    layout = addTab(layout, cliType, 'a-cli')
    layout = syncActiveShelf(layout)
    layout = bindMainChatSession(layout, 'sess-b', 'bot-b')
    layout = addTab(layout, gitType, 'b-git')
    const mounted = tabsForMount(layout, new Set(['a-cli', 'b-git']))
    expect(mounted.map((tab) => tab.key).sort()).toEqual(['a-cli', 'b-git'])
  })
})
