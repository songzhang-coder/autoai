/**
 * 「添加本机」后的只读上线探测：定时调用 GET /api/runtime/terminals（只读），
 * 检测是否存在 online:true 的终端；不创建/删除任何设备或终端。
 */

export type ProbeTerminal = { online: boolean }

export type TerminalOnlineProbeOptions = {
  fetchTerminals: () => Promise<{ terminals: ProbeTerminal[] }>
  onOnline: () => void
  onTimeout: () => void
  intervalMs?: number
  timeoutMs?: number
  setTimeoutFn?: (handler: () => void, timeout: number) => ReturnType<typeof setTimeout>
  clearTimeoutFn?: (handle: ReturnType<typeof setTimeout>) => void
}

export type TerminalOnlineProbe = {
  start: () => void
  stop: () => void
  isActive: () => boolean
}

export const TERMINAL_PROBE_INTERVAL_MS = 3000
export const TERMINAL_PROBE_TIMEOUT_MS = 5 * 60 * 1000

export function createTerminalOnlineProbe(options: TerminalOnlineProbeOptions): TerminalOnlineProbe {
  const intervalMs = options.intervalMs ?? TERMINAL_PROBE_INTERVAL_MS
  const timeoutMs = options.timeoutMs ?? TERMINAL_PROBE_TIMEOUT_MS
  const scheduled = options.setTimeoutFn ?? ((handler, ms) => setTimeout(handler, ms))
  const cancel = options.clearTimeoutFn ?? ((handle) => clearTimeout(handle))
  let active = false
  let timer: ReturnType<typeof setTimeout> | null = null
  let elapsedMs = 0
  let generation = 0

  const clearTimer = () => {
    if (timer !== null) {
      cancel(timer)
      timer = null
    }
  }

  const finish = (kind: 'online' | 'timeout') => {
    if (!active) return
    active = false
    clearTimer()
    if (kind === 'online') options.onOnline()
    else options.onTimeout()
  }

  const schedule = (gen: number) => {
    if (!active || gen !== generation) return
    timer = scheduled(() => {
      timer = null
      void tick(gen)
    }, intervalMs)
  }

  const tick = async (gen: number) => {
    if (!active || gen !== generation) return
    let online = false
    try {
      const result = await options.fetchTerminals()
      online = Array.isArray(result?.terminals) && result.terminals.some((row) => row.online === true)
    } catch {
      online = false
    }
    if (!active || gen !== generation) return
    if (online) {
      finish('online')
      return
    }
    elapsedMs += intervalMs
    if (elapsedMs >= timeoutMs) {
      finish('timeout')
      return
    }
    schedule(gen)
  }

  return {
    start() {
      if (active) return
      active = true
      elapsedMs = 0
      generation += 1
      clearTimer()
      schedule(generation)
    },
    stop() {
      active = false
      generation += 1
      clearTimer()
    },
    isActive() {
      return active
    },
  }
}
