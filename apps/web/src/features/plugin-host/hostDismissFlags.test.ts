import { describe, expect, it } from 'bun:test'
import { readDismissFlag, writeDismissFlag, type DismissFlagStorage } from './hostDismissFlags'

function memStorage(initial: Record<string, string> = {}): DismissFlagStorage & { data: Record<string, string> } {
  const data: Record<string, string> = { ...initial }
  return {
    data,
    getItem: (key) => (key in data ? data[key] : null),
    setItem: (key, value) => {
      data[key] = value
    },
  }
}

describe('readDismissFlag', () => {
  it('只有值为 1 才算已关闭', () => {
    const s = memStorage({ a: '1', b: '0', c: 'true' })
    expect(readDismissFlag(s, 'a')).toBe(true)
    expect(readDismissFlag(s, 'b')).toBe(false)
    expect(readDismissFlag(s, 'c')).toBe(false)
    expect(readDismissFlag(s, 'missing')).toBe(false)
  })

  it('存储为空或抛错时视为未关闭', () => {
    expect(readDismissFlag(null, 'a')).toBe(false)
    expect(readDismissFlag(undefined, 'a')).toBe(false)
    const boom: DismissFlagStorage = {
      getItem: () => {
        throw new Error('denied')
      },
      setItem: () => undefined,
    }
    expect(readDismissFlag(boom, 'a')).toBe(false)
  })
})

describe('writeDismissFlag', () => {
  it('写入 1 后可读回为已关闭', () => {
    const s = memStorage()
    writeDismissFlag(s, 'autobot.onboarding.dismissed')
    expect(s.data['autobot.onboarding.dismissed']).toBe('1')
    expect(readDismissFlag(s, 'autobot.onboarding.dismissed')).toBe(true)
  })

  it('存储为空或抛错时不抛出', () => {
    expect(() => writeDismissFlag(null, 'k')).not.toThrow()
    const boom: DismissFlagStorage = {
      getItem: () => null,
      setItem: () => {
        throw new Error('quota')
      },
    }
    expect(() => writeDismissFlag(boom, 'k')).not.toThrow()
  })
})
