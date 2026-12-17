/** 目录对话框的数据源：宿主按自己的作用域（会话/工作环境）实现。 */
export type DirSource = {
  /** 列出 dir 下的子目录名（已过滤隐藏目录）；目录不存在时抛错。 */
  children(dir: string): Promise<string[]>
  /** 创建目录 dir（工作区相对路径）。 */
  mkdir(dir: string): Promise<void>
}

export type DirRequestOptions = {
  title?: string
  /** 初始目录，工作区相对路径，"." 为根。 */
  current?: string
  source: DirSource
}

type DirRequest = DirRequestOptions & {
  resolve: (value: string | null) => void
}

type Listener = (request: DirRequest | null) => void

let listener: Listener | null = null
let active: DirRequest | null = null
const queue: DirRequest[] = []

function dispatch(request: DirRequest): void {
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

/** DirPickerHost 挂载时注册。 */
export function setDirPickerListener(next: Listener | null): void {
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

/** 全站目录选择对话框：选定返回工作区相对路径，取消返回 null。 */
export function requestDirectory(options: DirRequestOptions): Promise<string | null> {
  if (!listener) return Promise.resolve(null)
  return new Promise((resolve) => {
    let settled = false
    const request: DirRequest = {
      ...options,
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

export type { DirRequest }
