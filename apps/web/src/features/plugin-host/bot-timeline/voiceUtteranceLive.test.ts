import { afterEach, describe, expect, it } from 'vitest'
import { applyVoiceUtteranceEnvelope, subscribeVoiceUtterance } from './voiceUtteranceLive'

describe('applyVoiceUtteranceEnvelope', () => {
  const got: { sid: string; text: string; role: string }[] = []
  let unsub: (() => void) | undefined

  afterEach(() => {
    unsub?.()
    got.length = 0
  })

  it('emits final utterance only', () => {
    unsub = subscribeVoiceUtterance((sid, row) =>
      got.push({ sid, text: row.text, role: row.role }),
    )
    applyVoiceUtteranceEnvelope({
      type: 'voice.utterance',
      sessionId: 's1',
      data: { role: 'user', text: '半句', final: false, callId: 'c1' },
    })
    applyVoiceUtteranceEnvelope({
      type: 'voice.utterance',
      sessionId: 's1',
      data: { role: 'user', text: '你好', final: true, callId: 'c1' },
    })
    expect(got).toEqual([{ sid: 's1', text: '你好', role: 'user' }])
  })
})
