import { describe, expect, it } from 'bun:test'
import { displayLabels, fieldVisible } from './ManagedListEditor'
import type { SchemaProp } from './api'

const llmProp: SchemaProp = {
  type: 'array',
  'x-itemLabel': '{defaultModel} ({baseUrl})',
}

describe('displayLabels', () => {
  it('appends +1/+2 when the first template field repeats', () => {
    expect(
      displayLabels(
        [
          { id: 'a', defaultModel: 'gpt-4', baseUrl: 'https://a.test' },
          { id: 'b', defaultModel: 'gpt-4', baseUrl: 'https://b.test' },
          { id: 'c', defaultModel: 'gpt-4', baseUrl: 'https://c.test' },
          { id: 'd', defaultModel: 'opus', baseUrl: 'https://d.test' },
        ],
        llmProp,
      ),
    ).toEqual([
      'gpt-4 (https://a.test)',
      'gpt-4+1 (https://b.test)',
      'gpt-4+2 (https://c.test)',
      'opus (https://d.test)',
    ])
  })

  it('keeps unique names unchanged', () => {
    expect(
      displayLabels(
        [
          { id: 'a', defaultModel: 'a', baseUrl: 'https://a.test' },
          { id: 'b', defaultModel: 'b', baseUrl: 'https://b.test' },
        ],
        llmProp,
      ),
    ).toEqual(['a (https://a.test)', 'b (https://b.test)'])
  })
})

describe('fieldVisible', () => {
  it('shows fields when x-when matches draft protocol', () => {
    const codec: SchemaProp = {
      title: '输入编码',
      'x-when': { provider: ['realtime-sts', 'stt-tts'] },
    }
    expect(fieldVisible(codec, { provider: 'realtime-sts' })).toBe(true)
    expect(fieldVisible(codec, { provider: 'openai' })).toBe(false)
    expect(fieldVisible({ title: '模型' }, { provider: 'openai' })).toBe(true)
  })
})
