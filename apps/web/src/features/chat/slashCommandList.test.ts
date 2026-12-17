import { describe, expect, it } from 'bun:test'
import {
  mergeSlashCommands,
  sliceCommandsForPreview,
} from './slashCommandList'

describe('sliceCommandsForPreview', () => {
  it('shows first 5 and remaining count', () => {
    const items = [1, 2, 3, 4, 5, 6, 7]
    expect(sliceCommandsForPreview(items, false)).toEqual({
      visible: [1, 2, 3, 4, 5],
      moreCount: 2,
    })
  })

  it('shows all when expanded', () => {
    const items = [1, 2, 3, 4, 5, 6]
    expect(sliceCommandsForPreview(items, true)).toEqual({
      visible: items,
      moreCount: 0,
    })
  })
})

describe('mergeSlashCommands', () => {
  it('keeps builtins, skips duplicate plugin ids, sorts by label', () => {
    const items = mergeSlashCommands([
      { id: 'help', plugin: 'p', pluginId: 'p', description: '插件覆盖', insertText: '/help ' },
      { id: 'review', plugin: 'p', pluginId: 'p', description: '代码审查', insertText: '/review ' },
    ])
    expect(items.map((item) => item.id)).toEqual([
      'clear',
      'compact',
      'diff',
      'help',
      'review',
    ])
    expect(items.find((item) => item.id === 'help')?.description).toBe('显示可用命令')
  })

  it('does not invent a command from plugin name', () => {
    const items = mergeSlashCommands([])
    expect(items.map((item) => item.id)).toEqual(['clear', 'compact', 'diff', 'help'])
  })
})
