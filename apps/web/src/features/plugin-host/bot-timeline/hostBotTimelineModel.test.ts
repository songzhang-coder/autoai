import { describe, expect, it } from 'bun:test'
import {
  footBits,
  isNearBottom,
  roundKindLabel,
  taskStatus,
  tipFromView,
} from './hostBotTimelineModel'
import type { BotTimelineEntry } from './projectBotEntries'
import type { ChatTimelineSnapshot } from '@/features/chat/timelineTypes'

describe('hostBotTimelineModel', () => {
  it('joins truthy footer bits', () => {
    expect(footBits(['a', false, null, undefined, '', '  ', 'b'])).toBe('a · b')
    expect(footBits([])).toBe('')
  })

  it('maps task status to label and tone', () => {
    expect(taskStatus({ sessionId: 's', title: 't', running: true }, false)).toEqual({
      label: '进行中',
      tone: 'accent',
    })
    expect(taskStatus({ sessionId: 's', title: 't', running: true }, true)).toEqual({
      label: '正在停止',
      tone: 'warn',
    })
    expect(taskStatus({ sessionId: 's', title: 't', status: 'failed' }, false)).toEqual({
      label: '失败',
      tone: 'danger',
    })
    expect(taskStatus({ sessionId: 's', title: 't' }, false)).toEqual({
      label: '已结束',
      tone: 'muted',
    })
  })

  it('hides title for user entries and passes through others', () => {
    const base = { id: 'e1', kind: 'assistant', title: '回复' } as unknown as BotTimelineEntry
    expect(roundKindLabel({ ...base, kind: 'user' } as BotTimelineEntry)).toBe('')
    expect(roundKindLabel(base)).toBe('回复')
    expect(roundKindLabel({ ...base, title: '' } as BotTimelineEntry)).toBe('')
  })

  it('detects whether the rail is near the bottom', () => {
    expect(isNearBottom({ scrollHeight: 500, scrollTop: 400, clientHeight: 100 } as HTMLElement)).toBe(true)
    expect(isNearBottom({ scrollHeight: 500, scrollTop: 300, clientHeight: 100 } as HTMLElement)).toBe(false)
  })

  it('returns no live tip when not live and nothing pending', () => {
    const empty = { pendingEcho: '', items: [], units: [] } as unknown as ChatTimelineSnapshot
    expect(tipFromView(empty, false)).toEqual([])
  })
})
