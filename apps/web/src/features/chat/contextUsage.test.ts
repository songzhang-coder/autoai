import { describe, expect, test } from 'bun:test'
import {
  formatContextPercent,
  formatSharePercent,
  formatTokenCount,
  parseContextUsage,
} from './contextUsage'

describe('parseContextUsage', () => {
  test('解析百分比与分类', () => {
    const usage = parseContextUsage({
      totalTokens: 25000,
      rawMaxTokens: 100000,
      percentage: 25,
      categories: [{ id: 'conversation', name: 'Conversation', tokens: 25000, color: 'rgb(234,88,12)' }],
    })
    expect(usage).toEqual({
      totalTokens: 25000,
      rawMaxTokens: 100000,
      percentage: 25,
      categories: [
        { id: 'conversation', name: 'Conversation', tokens: 25000, color: 'rgb(234,88,12)' },
      ],
    })
    expect(formatContextPercent(usage)).toBe('25%')
  })

  test('空载荷返回 null', () => {
    expect(parseContextUsage(null)).toBeNull()
    expect(parseContextUsage({})).toBeNull()
    expect(formatContextPercent(null)).toBe('—')
  })

  test('一位小数百分比', () => {
    expect(formatContextPercent(parseContextUsage({ totalTokens: 1, rawMaxTokens: 10, percentage: 12.5 }))).toBe(
      '12.5%',
    )
  })

  test('formatTokenCount', () => {
    expect(formatTokenCount(480)).toBe('480')
    expect(formatTokenCount(3100)).toBe('3.1K')
    expect(formatTokenCount(204900)).toBe('204.9K')
  })
})

describe('formatSharePercent', () => {
  test('占比相对窗口上限', () => {
    expect(formatSharePercent(480, 256000)).toBe('0.2%')
    expect(formatSharePercent(204900, 256000)).toBe('80%')
    expect(formatSharePercent(10, 256000)).toBe('<0.1%')
  })
})
