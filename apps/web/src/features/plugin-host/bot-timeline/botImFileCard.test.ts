import { describe, expect, it } from 'vitest'
import { formatFileBytes } from './botImFileCard'

describe('formatFileBytes', () => {
  it('formats common sizes', () => {
    expect(formatFileBytes(undefined)).toBe('')
    expect(formatFileBytes(512)).toBe('512 B')
    expect(formatFileBytes(1536)).toBe('1.5 KB')
    expect(formatFileBytes(12 * 1024)).toBe('12 KB')
    expect(formatFileBytes(2.5 * 1024 * 1024)).toBe('2.5 MB')
  })
})
