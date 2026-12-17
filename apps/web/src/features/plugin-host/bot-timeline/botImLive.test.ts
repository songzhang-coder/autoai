import { afterEach, describe, expect, it } from 'vitest'
import {
  appendBotImLive,
  applyBotImLiveEnvelope,
  subscribeBotImLive,
} from './botImLive'

describe('applyBotImLiveEnvelope', () => {
  const got: {
    sid: string
    msg: {
      id?: string
      role: string
      type: string
      text?: string
      meta?: { callId?: string; answered?: boolean }
    }
  }[] = []
  let unsub: (() => void) | undefined

  afterEach(() => {
    unsub?.()
    got.length = 0
  })

  it('ignores assistant item.completed body', () => {
    unsub = subscribeBotImLive((sid, msg) => got.push({ sid, msg }))
    applyBotImLiveEnvelope({
      type: 'item.completed',
      sessionId: 's1',
      data: {
        index: 1,
        itemKind: 'assistant',
        message: { type: 'assistant', message: { content: [{ type: 'text', text: '正文' }] } },
      },
    })
    expect(got).toEqual([])
  })

  it('keeps user and wake notice', () => {
    unsub = subscribeBotImLive((sid, msg) => got.push({ sid, msg }))
    applyBotImLiveEnvelope({
      type: 'item.completed',
      sessionId: 's1',
      data: {
        index: 2,
        itemKind: 'user',
        message: { type: 'user', message: { content: [{ type: 'text', text: '你好' }] } },
      },
    })
    applyBotImLiveEnvelope({
      type: 'item.completed',
      sessionId: 's1',
      data: {
        index: 3,
        itemKind: 'user',
        beat: 'wake',
        scheduledTrigger: true,
        message: {
          type: 'user',
          message: { content: [{ type: 'text', text: '继续岗位职责\n本轮焦点：巡检' }] },
        },
      },
    })
    expect(got.map((row) => row.msg.role)).toEqual(['user', 'notice'])
  })

  it('projects channel.reply image', () => {
    unsub = subscribeBotImLive((sid, msg) => got.push({ sid, msg }))
    applyBotImLiveEnvelope({
      type: 'channel.reply',
      sessionId: 's1',
      timestamp: '2026-11-23T03:44:01Z',
      data: {
        kind: 'image',
        absPath: '/home/autoai/a.png',
        name: 'a.png',
        title: '进展',
        mime: 'image/jpeg',
        size: 12,
      },
    })
    expect(got).toHaveLength(1)
    expect(got[0]?.msg.type).toBe('image')
    expect(got[0]?.msg.text).toBe('进展')
    expect(got[0]?.msg.id).toContain('2026-11-23T03:44:01Z')
  })

  it('keeps same media path when timestamps differ', () => {
    unsub = subscribeBotImLive((sid, msg) => got.push({ sid, msg }))
    const base = {
      type: 'channel.reply',
      sessionId: 's1',
      data: {
        kind: 'file',
        absPath: '/home/autoai/deck.pdf',
        name: 'deck.pdf',
        title: 'deck.pdf',
        mime: 'application/pdf',
        size: 9,
      },
    }
    applyBotImLiveEnvelope({ ...base, ts: '2026-11-23T03:44:01Z' })
    applyBotImLiveEnvelope({ ...base, ts: '2026-11-23T03:47:13Z' })
    expect(got).toHaveLength(2)
    expect(got[0]?.msg.id).not.toBe(got[1]?.msg.id)
  })

  it('projects channel.reply form', () => {
    unsub = subscribeBotImLive((sid, msg) => got.push({ sid, msg }))
    applyBotImLiveEnvelope({
      type: 'channel.reply',
      sessionId: 's1',
      data: {
        kind: 'form',
        callId: 'c1',
        title: '部署',
        questions: [{ question: '环境？' }],
      },
    })
    expect(got).toHaveLength(1)
    expect(got[0]?.msg.type).toBe('form')
    expect(got[0]?.msg.meta?.callId).toBe('c1')
    expect(got[0]?.msg.meta?.answered).toBeUndefined()
  })

  it('projects an answered form as handled', () => {
    unsub = subscribeBotImLive((sid, msg) => got.push({ sid, msg }))
    applyBotImLiveEnvelope({
      type: 'channel.reply',
      sessionId: 's1',
      data: {
        kind: 'form',
        callId: 'c1',
        title: '部署',
        answered: true,
        questions: [{ question: '环境？' }],
      },
    })
    expect(got[0]?.msg.meta?.answered).toBe(true)
  })

  it('projects channel.ingress as user preview', () => {
    unsub = subscribeBotImLive((sid, msg) => got.push({ sid, msg }))
    applyBotImLiveEnvelope({
      type: 'channel.ingress',
      sessionId: 's1',
      ts: '2026-11-23T08:45:00Z',
      data: { text: '[IM][私聊] 你好' },
    })
    expect(got).toHaveLength(1)
    expect(got[0]?.msg.role).toBe('user')
    expect(got[0]?.msg.text).toBe('[IM][私聊] 你好')
    expect(got[0]?.msg.id.startsWith('ingress:')).toBe(true)
  })
})

describe('appendBotImLive', () => {
  it('skips duplicate id', () => {
    const first = appendBotImLive([], { id: 'a', role: 'user', type: 'text', text: '旧' })
    const again = appendBotImLive(first, { id: 'a', role: 'user', type: 'text', text: '旧' })
    expect(again.map((row) => row.id)).toEqual(['a'])
  })

  it('keeps a repeated ingress after the thread has moved on', () => {
    const history = appendBotImLive(
      [
        { id: 'user:s:1', role: 'user', type: 'text', text: '你好' },
        { id: 'reply:1', role: 'assistant', type: 'text', text: '在' },
      ],
      { id: 'ingress:s:t2:你好', role: 'user', type: 'text', text: '你好' },
    )
    expect(history.map((row) => row.id)).toEqual(['user:s:1', 'reply:1', 'ingress:s:t2:你好'])
  })

  it('skips ingress when the latest row is already that user text', () => {
    const again = appendBotImLive(
      [{ id: 'user:s:9', role: 'user', type: 'text', text: '你好' }],
      { id: 'ingress:s:t:你好', role: 'user', type: 'text', text: '你好' },
    )
    expect(again.map((row) => row.id)).toEqual(['user:s:9'])
  })

  it('drops ingress preview once real user text lands', () => {
    const withIngress = appendBotImLive([], {
      id: 'ingress:s:t:你好',
      role: 'user',
      type: 'text',
      text: '你好',
    })
    const settled = appendBotImLive(withIngress, {
      id: 'user:s:9',
      role: 'user',
      type: 'text',
      text: '你好',
    })
    expect(settled.map((row) => row.id)).toEqual(['user:s:9'])
  })
})
