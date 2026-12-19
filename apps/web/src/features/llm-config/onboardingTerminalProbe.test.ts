import { describe, expect, it, jest } from 'bun:test'
import { createTerminalOnlineProbe } from './onboardingTerminalProbe'

const flush = async () => {
  for (let i = 0; i < 4; i += 1) await Promise.resolve()
}

describe('onboardingTerminalProbe', () => {
  it('switches from waiting to online when a terminal comes online', async () => {
    jest.useFakeTimers()
    try {
      const fetchTerminals = jest
        .fn()
        .mockResolvedValueOnce({ terminals: [{ online: false }] })
        .mockResolvedValueOnce({ terminals: [{ online: true }] })
      const onOnline = jest.fn()
      const onTimeout = jest.fn()
      const probe = createTerminalOnlineProbe({
        fetchTerminals,
        onOnline,
        onTimeout,
        intervalMs: 3000,
        timeoutMs: 15000,
      })
      probe.start()
      expect(probe.isActive()).toBe(true)
      expect(fetchTerminals).not.toHaveBeenCalled()

      jest.advanceTimersByTime(3000)
      await flush()
      expect(fetchTerminals).toHaveBeenCalledTimes(1)
      expect(onOnline).not.toHaveBeenCalled()
      expect(probe.isActive()).toBe(true)

      jest.advanceTimersByTime(3000)
      await flush()
      expect(fetchTerminals).toHaveBeenCalledTimes(2)
      expect(onOnline).toHaveBeenCalledTimes(1)
      expect(onTimeout).not.toHaveBeenCalled()
      expect(probe.isActive()).toBe(false)

      jest.advanceTimersByTime(30000)
      await flush()
      expect(fetchTerminals).toHaveBeenCalledTimes(2)
      expect(onOnline).toHaveBeenCalledTimes(1)
    } finally {
      jest.useRealTimers()
    }
  })

  it('times out after the configured window when no terminal comes online', async () => {
    jest.useFakeTimers()
    try {
      const fetchTerminals = jest.fn().mockResolvedValue({ terminals: [{ online: false }] })
      const onOnline = jest.fn()
      const onTimeout = jest.fn()
      const probe = createTerminalOnlineProbe({
        fetchTerminals,
        onOnline,
        onTimeout,
        intervalMs: 3000,
        timeoutMs: 9000,
      })
      probe.start()
      for (let i = 0; i < 3; i += 1) {
        jest.advanceTimersByTime(3000)
        await flush()
      }
      expect(fetchTerminals).toHaveBeenCalledTimes(3)
      expect(onOnline).not.toHaveBeenCalled()
      expect(onTimeout).toHaveBeenCalledTimes(1)
      expect(probe.isActive()).toBe(false)
      jest.advanceTimersByTime(30000)
      await flush()
      expect(fetchTerminals).toHaveBeenCalledTimes(3)
    } finally {
      jest.useRealTimers()
    }
  })

  it('stops cleanly on unmount/stop and ignores in-flight responses', async () => {
    jest.useFakeTimers()
    try {
      let resolveFetch: (v: { terminals: { online: boolean }[] }) => void = () => undefined
      const fetchTerminals = jest.fn(
        () =>
          new Promise<{ terminals: { online: boolean }[] }>((resolve) => {
            resolveFetch = resolve
          }),
      )
      const onOnline = jest.fn()
      const onTimeout = jest.fn()
      const probe = createTerminalOnlineProbe({
        fetchTerminals,
        onOnline,
        onTimeout,
        intervalMs: 3000,
        timeoutMs: 9000,
      })
      probe.start()
      jest.advanceTimersByTime(3000)
      expect(fetchTerminals).toHaveBeenCalledTimes(1)
      // 模拟组件卸载：停止探测后再返回 online 响应，不应再触发回调或继续轮询。
      probe.stop()
      resolveFetch({ terminals: [{ online: true }] })
      await flush()
      expect(onOnline).not.toHaveBeenCalled()
      expect(onTimeout).not.toHaveBeenCalled()
      expect(probe.isActive()).toBe(false)
      jest.advanceTimersByTime(30000)
      await flush()
      expect(fetchTerminals).toHaveBeenCalledTimes(1)
    } finally {
      jest.useRealTimers()
    }
  })

  it('keeps polling after transient fetch errors until timeout', async () => {
    jest.useFakeTimers()
    try {
      const fetchTerminals = jest
        .fn()
        .mockRejectedValueOnce(new Error('network'))
        .mockResolvedValueOnce({ terminals: [{ online: true }] })
      const onOnline = jest.fn()
      const onTimeout = jest.fn()
      const probe = createTerminalOnlineProbe({
        fetchTerminals,
        onOnline,
        onTimeout,
        intervalMs: 3000,
        timeoutMs: 9000,
      })
      probe.start()
      jest.advanceTimersByTime(3000)
      await flush()
      expect(fetchTerminals).toHaveBeenCalledTimes(1)
      jest.advanceTimersByTime(3000)
      await flush()
      expect(fetchTerminals).toHaveBeenCalledTimes(2)
      expect(onOnline).toHaveBeenCalledTimes(1)
    } finally {
      jest.useRealTimers()
    }
  })
})
