import { describe, expect, it } from 'bun:test'
import {
  formatBotWakeParts,
  normalizeTasks,
  normalizeWakeBlocks,
  normalizeWakeCron,
  wakeBlockLabel,
  wakeBlocksOf,
  wakeCronOf,
  wakeRingPercentage,
} from './botListFormat'
import type { BotListItem } from './botListApi'

describe('botListFormat', () => {
  it('normalizes tasks and drops entries without sessionId', () => {
    const tasks = normalizeTasks([
      null,
      { sessionId: '', title: 'skip' },
      {
        sessionId: ' work-1 ',
        title: ' 修告警 ',
        status: 'failed',
        createdAt: '2026-01-01T00:00:00Z',
        startedAt: '',
        durationMs: 12.9,
        totalTokens: -5,
        additions: '3',
        deletions: '2.7',
        changedFiles: 'x',
        running: 1,
      },
    ])
    expect(tasks).toHaveLength(1)
    expect(tasks[0]).toEqual({
      sessionId: 'work-1',
      title: '修告警',
      status: 'failed',
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '',
      startedAt: '2026-01-01T00:00:00Z',
      endedAt: '',
      durationMs: 12,
      totalTokens: 0,
      additions: 3,
      deletions: 2,
      changedFiles: 0,
      running: true,
    })
    expect(normalizeTasks(null)).toEqual([])
  })

  it('normalizes wake cron entries with defaults and dedupe', () => {
    const rows = normalizeWakeCron([
      { id: '', expr: ' 0 9 * * * ', tz: 'Asia/Shanghai', text: ' 早报 ' },
      { id: 'default', expr: '0 10 * * *' },
      { id: 'x', expr: '' },
      'bad',
    ])
    expect(rows).toEqual([
      { id: 'default', expr: '0 9 * * *', tz: 'Asia/Shanghai', text: '早报' },
    ])
    expect(normalizeWakeCron(undefined)).toEqual([])
  })

  it('normalizes wake blocks and maps display labels', () => {
    expect(normalizeWakeBlocks(undefined, '')).toEqual({})
    expect(normalizeWakeBlocks(undefined, 'plain')).toEqual({ assistant: 'plain' })
    expect(normalizeWakeBlocks({ ' task:1 ': ' job ', '': 'x', k: ' ' }, 'ignored')).toEqual({
      'task:1': 'job',
    })
    expect(wakeBlockLabel('assistant')).toBe('助手')
    expect(wakeBlockLabel('session')).toBe('会话')
    expect(wakeBlockLabel('task:abc')).toBe('长任务')
    expect(wakeBlockLabel('custom')).toBe('custom')
    expect(wakeBlockLabel('')).toBe('未知')
  })

  it('lists wake blocks with assistant first and sorted keys', () => {
    const bot = {
      wakeBlocks: { 'task:b': 'B', assistant: 'Main', 'task:a': 'A', empty: ' ' },
    } as unknown as BotListItem
    expect(wakeBlocksOf(bot).map((row) => row.key)).toEqual(['assistant', 'task:a', 'task:b'])
    expect(wakeBlocksOf(bot)[0]).toEqual({ key: 'assistant', label: '助手', text: 'Main' })
    const legacy = { wakeText: ' legacy ' } as unknown as BotListItem
    expect(wakeBlocksOf(legacy)).toEqual([{ key: 'assistant', label: '助手', text: 'legacy' }])
    expect(wakeBlocksOf(null)).toEqual([])
  })

  it('formats wake parts and ring percentage', () => {
    const future = new Date(Date.now() + 60_000).toISOString()
    const bot = {
      wakeText: 'do',
      wakeBlocks: { assistant: 'do' },
      wakeCron: [{ id: 'c1', expr: '0 9 * * *' }],
      nextWakeAt: future,
    } as unknown as BotListItem
    const parts = formatBotWakeParts(bot)
    expect(parts?.text).toBe('do')
    expect(parts?.blocks[0].key).toBe('assistant')
    expect(parts?.cron).toHaveLength(1)
    expect(parts?.when).not.toBe('')
    expect(wakeCronOf(bot)).toHaveLength(1)
    const ring = wakeRingPercentage(bot)
    expect(ring).not.toBeNull()
    expect(ring as number).toBeGreaterThanOrEqual(8)
    expect(ring as number).toBeLessThanOrEqual(100)
    expect(formatBotWakeParts(null)).toBeNull()
    expect(wakeRingPercentage(null)).toBeNull()
    expect(wakeRingPercentage({ wakeText: '', nextWakeAt: '' } as unknown as BotListItem)).toBeNull()
    expect(wakeRingPercentage({ wakeText: 'x' } as unknown as BotListItem)).toBe(40)
  })
})
