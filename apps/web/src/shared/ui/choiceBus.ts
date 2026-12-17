export type ChoiceOption = {
  value: string
  label: string
  description?: string
}

export type ChoiceRequestOptions = {
  title: string
  message?: string
  options: ChoiceOption[]
  defaultValue?: string
  confirmLabel?: string
  cancelLabel?: string
}

type ChoiceRequest = ChoiceRequestOptions & {
  resolve: (value: string | null) => void
}

type Listener = (request: ChoiceRequest | null) => void

let listener: Listener | null = null
let active: ChoiceRequest | null = null
const queue: ChoiceRequest[] = []

function dispatch(request: ChoiceRequest): void {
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

/** ChoiceHost 挂载时注册。 */
export function setChoiceListener(next: Listener | null): void {
  listener = next
  if (!next) {
    const stranded = active ? [active, ...queue] : [...queue]
    active = null
    queue.length = 0
    for (const item of stranded) item.resolve(null)
    return
  }
  if (active) next(active)
}

/**
 * 全站单选弹层：优先走 ChoiceHost；无 Host 时回退 window.prompt。
 */
export function requestChoice(
  options: ChoiceRequestOptions,
): Promise<string | null> {
  const title = String(options.title || '').trim() || '请选择'
  const opts = Array.isArray(options.options) ? options.options : []
  if (!opts.length) return Promise.resolve(null)
  if (!listener) {
    const hint = opts
      .map((o) => `${o.value}${o.description ? `=${o.description}` : ''}`)
      .join(' / ')
    const raw =
      window.prompt(
        `${title}\n${options.message || ''}\n${hint}`.trim(),
        options.defaultValue || opts[0].value,
      ) || ''
    const hit = opts.find((o) => o.value === raw.trim())
    return Promise.resolve(hit ? hit.value : null)
  }
  return new Promise((resolve) => {
    let settled = false
    const request: ChoiceRequest = {
      ...options,
      title,
      resolve: (value) => {
        if (settled) return
        settled = true
        resolve(value)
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
