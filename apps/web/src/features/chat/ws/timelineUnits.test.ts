import { describe, expect, it } from 'vitest'
import {
  appendLiveMessageToUnits,
  parseTimelineUnits,
} from './timelineUnits'

describe('appendLiveMessageToUnits', () => {
  it('writes tool input so live rows can expand without hydrate', () => {
    const next = appendLiveMessageToUnits(
      [],
      {
        type: 'assistant',
        content: [
          {
            type: 'tool_use',
            id: 't1',
            name: 'Bash',
            title: 'list files',
            input: { command: 'ls', reason: 'list files' },
          },
        ],
      },
      { sessionId: 's1' },
    )
    expect(next).toHaveLength(1)
    const tool = next[0]
    expect(tool.kind).toBe('tool')
    if (tool.kind !== 'tool') return
    expect(tool.toolUseId).toBe('t1')
    expect(tool.listTitle).toBe('list files')
    expect(tool.statusClass).toBe('is-running')
    expect(tool.input).toContain('"command"')
    expect(tool.input).toContain('ls')
    expect(tool.sessionId).toBe('s1')
    expect(tool.historySummary).toBeUndefined()
  })

  it('writes tool_result body onto the matching row', () => {
    const started = appendLiveMessageToUnits([], {
      type: 'assistant',
      content: [
        {
          type: 'tool_use',
          id: 't1',
          name: 'Bash',
          title: 'list files',
          input: { command: 'ls' },
        },
      ],
    })
    const done = appendLiveMessageToUnits(started, {
      type: 'user',
      content: [
        {
          type: 'tool_result',
          tool_use_id: 't1',
          content: [{ type: 'text', text: 'a.txt\nb.txt' }],
          durationMs: 1200,
        },
      ],
    })
    const tool = done[0]
    expect(tool.kind).toBe('tool')
    if (tool.kind !== 'tool') return
    expect(tool.statusClass).toBe('is-ok')
    expect(tool.statusLabel).toContain('成功')
    expect(tool.result).toBe('a.txt\nb.txt')
  })
})

describe('parseTimelineUnits', () => {
  it('keeps historySummary cursor for expand hydrate', () => {
    const units = parseTimelineUnits([
      {
        kind: 'tool',
        toolUseId: 't1',
        name: 'Bash',
        listTitle: 'list files',
        summary: 'list files',
        statusLabel: '成功 · 1.2s',
        statusClass: 'is-ok',
        input: '',
        result: '',
        historySummary: true,
        historyCursor: 'c0',
        sessionId: 's1',
      },
    ])
    expect(units).toHaveLength(1)
    const tool = units[0]
    expect(tool.kind).toBe('tool')
    if (tool.kind !== 'tool') return
    expect(tool.historySummary).toBe(true)
    expect(tool.historyCursor).toBe('c0')
    expect(tool.sessionId).toBe('s1')
  })
})
