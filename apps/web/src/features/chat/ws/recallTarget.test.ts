import { describe, expect, it } from 'bun:test'
import { findRecallTarget } from './ChatTranscriptParse'

function user(text: string, extra: Record<string, unknown> = {}) {
  return { message: { type: 'user', ...extra, message: { role: 'user', content: [{ type: 'text', text }] } } }
}

const assistant = { message: { type: 'assistant', message: { role: 'assistant', content: 'ok' } } }
const toolUse = {
  message: {
    type: 'assistant',
    message: { role: 'assistant', content: [{ type: 'tool_use', id: 't1', name: 'Bash', input: {} }] },
  },
}
const toolResult = {
  message: {
    type: 'user',
    message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: 't1', content: 'done' }] },
  },
}

describe('findRecallTarget', () => {
  it('picks the latest user prompt', () => {
    expect(findRecallTarget([user('a'), assistant, user('b'), assistant])).toEqual({ index: 2, text: 'b' })
  })

  it('offers nothing once the latest turn has called tools', () => {
    expect(findRecallTarget([user('a'), assistant, user('b'), toolUse, toolResult, assistant])).toBeNull()
    expect(findRecallTarget([user('a'), toolUse, toolResult, assistant, user('b')])).toEqual({ index: 4, text: 'b' })
  })

  it('starts a skill turn at the command card', () => {
    const card = user('<command-message>deploy</command-message>\n<command-name>/deploy</command-name>\n<command-args>web</command-args>')
    expect(findRecallTarget([user('a'), assistant, card, user('技能正文')])).toEqual({
      index: 2,
      text: '/deploy web',
    })
  })

  it('offers nothing when the latest input came from a channel', () => {
    expect(findRecallTarget([user('a'), assistant, user('<channel source="im">hi</channel>')])).toBeNull()
  })

  it('ignores hidden meta messages and empty buffers', () => {
    expect(findRecallTarget([user('a'), user('注入', { isMeta: true })])).toEqual({ index: 0, text: 'a' })
    expect(findRecallTarget([])).toBeNull()
  })

  it('skips scheduled wake beats when choosing recall', () => {
    expect(
      findRecallTarget([
        user('a'),
        { ...user('巡检IM'), scheduledTrigger: true },
      ]),
    ).toEqual({ index: 0, text: 'a' })
  })
})
