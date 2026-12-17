import { afterEach, describe, expect, it } from 'vitest'
import { emitBotWakeChanged, subscribeBotWakeChanged } from './botWakeBus'
import { applyHostEnvelope } from './hostEnvelope'

describe('botWakeBus', () => {
  const unsubs: Array<() => void> = []
  afterEach(() => {
    while (unsubs.length) unsubs.pop()?.()
  })

  it('emits append wake blocks for the wake panel', () => {
    const got: Array<{ id: string; wakeText: string }> = []
    unsubs.push(
      subscribeBotWakeChanged((patch) => {
        got.push({ id: patch.id, wakeText: patch.wakeText })
      }),
    )
    emitBotWakeChanged({
      id: 'b1',
      sessionId: 's1',
      nextWakeAt: '2026-11-24T08:00:00Z',
      wakeText: '[IM][私聊] 示例乙：地址到了',
      wakeBlocks: { 'im-bot': '[IM][私聊] 示例乙：地址到了' },
      wakeCron: [],
    })
    expect(got).toEqual([{ id: 'b1', wakeText: '[IM][私聊] 示例乙：地址到了' }])
  })

  it('host envelope bot.wake.changed reaches the bus', () => {
    const got: string[] = []
    unsubs.push(subscribeBotWakeChanged((patch) => got.push(patch.id)))
    applyHostEnvelope({
      type: 'bot.wake.changed',
      sessionId: 's1',
      data: {
        id: 'b2',
        sessionId: 's1',
        nextWakeAt: '2026-11-24T08:00:00Z',
        wakeText: '巡检',
        wakeBlocks: { assistant: '巡检' },
      },
    })
    expect(got).toEqual(['b2'])
  })
})
