import { describe, expect, it } from 'bun:test'
import { extractContentRows, matchHostOption } from './contentFetch'

describe('extractContentRows', () => {
  it('reads items path', () => {
    expect(extractContentRows({ results: [{ id: 'a' }] }, 'results')).toEqual([{ id: 'a' }])
  })

  it('throws when items path misses an array payload', () => {
    expect(() => extractContentRows([{ id: 'a' }], 'results')).toThrow(/content.items="results"/)
  })

  it('throws when items path is missing', () => {
    expect(() => extractContentRows({ count: 1 }, 'results')).toThrow(/对象键 count/)
  })

  it('allows empty arrays', () => {
    expect(extractContentRows({ results: [] }, 'results')).toEqual([])
  })

  it('throws when the declared items path is missing', () => {
    expect(() => extractContentRows({ settings: {} }, 'settings.repos')).toThrow('content.items="settings.repos"')
  })

  it('throws when items is undeclared and the response is not an array', () => {
    expect(() => extractContentRows({ repos: [] }, '')).toThrow('未声明 content.items')
  })
})

describe('matchHostOption', () => {
  const options = [
    {
      value: '10.0.0.1',
      label: '10.0.0.1',
      raw: { id: 'aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee', ip: '10.0.0.1' },
    },
  ]

  it('matches by IP value', () => {
    expect(matchHostOption(options, '10.0.0.1')?.value).toBe('10.0.0.1')
  })
})
