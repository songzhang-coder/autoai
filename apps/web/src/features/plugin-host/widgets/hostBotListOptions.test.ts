import { describe, expect, it } from 'bun:test'
import { parsePluginProviderRows, parsePluginSlots, slotAlsoBoundMap } from './hostBotListOptions'
import type { BotListItem } from '../botListApi'

describe('hostBotListOptions', () => {
  it('parses plugin provider rows and surfaces errors', () => {
    const rows = parsePluginProviderRows({
      providers: [
        { id: ' p1 ', label: ' Provider One ' },
        { id: 'p2' },
        { id: '' },
        null,
        'bad',
      ],
    })
    expect(rows).toEqual([
      { value: 'p1', label: 'Provider One' },
      { value: 'p2', label: 'p2' },
    ])
    expect(() => parsePluginProviderRows({ error: 'plugin failed' })).toThrow('plugin failed')
    expect(parsePluginProviderRows(null)).toEqual([])
    expect(parsePluginProviderRows({ providers: 'nope' })).toEqual([])
  })

  it('parses plugin slot rows with dedupe and occupancy', () => {
    const occupied = new Map([['im/chat', '助手A']])
    const seen = new Set<string>(['im/chat'])
    const slots = parsePluginSlots(
      {
        slots: [
          { id: 'chat', title: 'Chat' },
          { id: 'wake', title: ' Wake ' },
          { id: 'wake', title: 'Dup' },
          { id: '' },
          { id: 'no-title' },
        ],
      },
      'im',
      occupied,
      seen,
    )
    expect(slots).toEqual([
      { value: 'im/wake', label: 'Wake', occupiedBy: '' },
      { value: 'im/no-title', label: 'no-title', occupiedBy: '' },
    ])
    expect(seen.has('im/wake')).toBe(true)
    expect(() => parsePluginSlots({ error: 'slots failed' }, 'im', occupied, seen)).toThrow('slots failed')
    expect(parsePluginSlots(undefined, 'im', occupied, seen)).toEqual([])

    const fresh = parsePluginSlots({ slots: [{ id: 'chat' }] }, 'im', occupied, new Set())
    expect(fresh).toEqual([{ value: 'im/chat', label: 'chat', occupiedBy: '助手A' }])
  })

  it('maps slots also bound by other bots into readable titles', () => {
    const bots = [
      { id: 'bot-1', title: '当前', wakeText: 'w1', channelSlots: ['im/chat'] },
      { id: 'bot-2', title: '助手A', wakeText: 'w2', channelSlots: ['im/chat', 'im/wake'] },
      { id: 'bot-3', title: '助手B', wakeText: 'w3', channelSlots: ['im/chat'] },
      { id: 'bot-2', title: '助手A', wakeText: 'w2', channelSlots: ['im/chat'] },
      { id: '', title: '无 id', wakeText: 'wX', channelSlots: ['im/chat'] },
    ] as unknown as BotListItem[]
    const occupied = slotAlsoBoundMap(bots, 'bot-1', (bot) => bot.channelSlots || [])
    expect(occupied.get('im/chat')).toBe('助手A、助手B')
    expect(occupied.get('im/wake')).toBe('助手A')
    expect(occupied.has('none')).toBe(false)
    const wake = slotAlsoBoundMap(bots, 'bot-1', (bot) => bot.wakeSlots || [])
    expect(wake.size).toBe(0)
  })
})
