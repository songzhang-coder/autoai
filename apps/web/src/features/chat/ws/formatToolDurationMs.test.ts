import { describe, expect, it } from 'vitest'
import { formatToolDurationMs } from './ChatTranscriptSnapshot'

describe('formatToolDurationMs', () => {
  it('formats sub-minute durations as seconds', () => {
    expect(formatToolDurationMs(0)).toBe('0s')
    expect(formatToolDurationMs(1200)).toBe('1.2s')
    expect(formatToolDurationMs(1000)).toBe('1s')
    expect(formatToolDurationMs(12_000)).toBe('12s')
  })

  it('formats longer durations as m:ss', () => {
    expect(formatToolDurationMs(65_000)).toBe('1:05')
    expect(formatToolDurationMs(60_000)).toBe('1:00')
  })
})
