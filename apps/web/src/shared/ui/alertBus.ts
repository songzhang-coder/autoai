export type AlertTone = 'info' | 'error' | 'success'

export type AlertOptions = {
  title?: string
  message: string
  tone?: AlertTone
  confirmLabel?: string
}

type AlertRequest = AlertOptions & {
  resolve: () => void
}

type Listener = (request: AlertRequest | null) => void

let listener: Listener | null = null
let active: AlertRequest | null = null
const queue: AlertRequest[] = []

function dispatch(request: AlertRequest): void {
  active = request
  listener?.(request)
}

function finishActive(): void {
  active = null
  const next = queue.shift()
  if (next && listener) {
    dispatch(next)
    return
  }
  listener?.(null)
}

/** AlertHost 挂载时注册。 */
export function setAlertListener(next: Listener | null): void {
  listener = next
  if (!next) {
    const stranded = active ? [active, ...queue] : [...queue]
    active = null
    queue.length = 0
    for (const item of stranded) item.resolve()
    return
  }
  if (active) next(active)
}

/**
 * 全站阻塞提示：优先走 AlertDialog；无 Host 时回退 window.alert。
 * 并发调用排队，避免前一个 Promise 永远不 settle。
 */
export function requestAlert(options: AlertOptions | string): Promise<void> {
  const normalized: AlertOptions =
    typeof options === 'string' ? { message: options } : options
  const message = String(normalized.message || '').trim() || '操作完成'
  const title =
    String(normalized.title || '').trim() ||
    (normalized.tone === 'error'
      ? '出错了'
      : normalized.tone === 'success'
        ? '完成'
        : '提示')

  if (!listener) {
    window.alert(normalized.title ? `${title}\n${message}` : message)
    return Promise.resolve()
  }

  return new Promise((resolve) => {
    let settled = false
    const request: AlertRequest = {
      ...normalized,
      title,
      message,
      resolve: () => {
        if (settled) return
        settled = true
        resolve()
        finishActive()
      },
    }
    if (active) {
      queue.push(request)
      return
    }
    dispatch(request)
  })
}
