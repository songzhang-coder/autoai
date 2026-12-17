import { describe, expect, it } from 'bun:test'
import {
  readWorkSessionIdFromHash,
  workSessionHash,
} from './workSessionUrl'

describe('workSessionHash', () => {
  it('builds #s/<id> for a session', () => {
    expect(workSessionHash('abc-123')).toBe('#s/abc-123')
  })

  it('returns empty for draft', () => {
    expect(workSessionHash('')).toBe('')
    expect(workSessionHash('   ')).toBe('')
  })

  it('encodes special characters', () => {
    expect(workSessionHash('a/b')).toBe('#s/a%2Fb')
  })
})

describe('readWorkSessionIdFromHash', () => {
  it('reads #s/<id>', () => {
    expect(readWorkSessionIdFromHash('#s/sess-1')).toBe('sess-1')
  })

  it('decodes encoded ids', () => {
    expect(readWorkSessionIdFromHash('#s/a%2Fb')).toBe('a/b')
  })

  it('ignores other hashes', () => {
    expect(readWorkSessionIdFromHash('#download')).toBe('')
    expect(readWorkSessionIdFromHash('#sess-1')).toBe('')
    expect(readWorkSessionIdFromHash('')).toBe('')
  })
})
