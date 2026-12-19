import { describe, expect, it } from 'bun:test'
import type { ChatTimelineSnapshot } from '@/features/chat/timelineTypes'
import {
  beatNoticeLead,
  entryMessages,
  firstLine,
  flattenEntryTools,
  flattenTimelineUnits,
  looksLikeWakePrompt,
  railDisplayText,
  shortSessionId,
  taskRailLead,
  wakeFocusLead,
} from './projectBotEntriesFormat'

describe('projectBotEntriesFormat', () => {
  it('firstLine trims to first line and ellipsizes beyond max', () => {
        expect(firstLine('  hello  \nworld')).toBe('hello  ')
    expect(firstLine('abcdefghij', 5)).toBe('abcd…')
  })

  it('detects standing wake prompts and extracts wake focus', () => {
    expect(looksLikeWakePrompt('继续岗位职责')).toBe(true)
    expect(looksLikeWakePrompt('普通问题')).toBe(false)
    expect(wakeFocusLead('继续岗位职责\n本轮焦点：检查发布')).toBe('检查发布')
    expect(wakeFocusLead('')).toBe('继续岗位职责')
    expect(beatNoticeLead('开工', '继续岗位职责')).toBe('')
    expect(beatNoticeLead('Resume', '第一行\n第二行')).toBe('第一行')
    expect(beatNoticeLead('Wake', '继续岗位职责\n本轮焦点：巡检')).toBe('巡检')
  })

  it('railDisplayText strips markdown and shortens UUIDs', () => {
    expect(railDisplayText('![img](http://x) **粗体** [链接](http://y)')).toBe('粗体 链接')
    expect(railDisplayText('12345678-1234-1234-1234-123456789abc')).toBe('12345678…')
  })

  it('shortSessionId and taskRailLead handle missing or uuid titles', () => {
    expect(shortSessionId('abcdef123456')).toBe('abcdef12')
    expect(taskRailLead({ title: '', sessionId: 's1' })).toBe('未命名长任务')
    expect(taskRailLead({ title: '12345678-1234-1234-1234-123456789abc', sessionId: 's' })).toBe(
      '未命名长任务',
    )
    expect(taskRailLead({ title: '发布核查', sessionId: 's' })).toBe('发布核查')
  })

  it('flattens snapshot units and splits tools / messages', () => {
    const snap = {
      blocks: [
        {
          units: [
            { kind: 'message', type: 'user', text: 'hi' },
            { kind: 'tool', toolUseId: 't1' },
            { kind: 'toolGroup', hidden: [{ kind: 'tool', toolUseId: 't2' }], last: { kind: 'tool', toolUseId: 't3' } },
            { kind: 'message', type: 'assistant', text: 'yo' },
          ],
        },
      ],
    } as unknown as ChatTimelineSnapshot
    const units = flattenTimelineUnits(snap)
    expect(units).toHaveLength(4)
    expect(flattenEntryTools(units).map((t) => (t as { toolUseId: string }).toolUseId)).toEqual([
      't1',
      't2',
      't3',
    ])
    expect(entryMessages(units, 'user')).toHaveLength(1)
    expect(entryMessages(units, 'assistant')).toHaveLength(1)
  })
})
