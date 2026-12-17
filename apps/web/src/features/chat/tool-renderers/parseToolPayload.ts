/** 从工具行 input 字符串安全解析 JSON 对象。 */
export function parseToolInputObject(
  input: string | undefined | null,
): Record<string, unknown> | null {
  if (!input || typeof input !== 'string') return null
  const trimmed = input.trim()
  if (!trimmed || (trimmed[0] !== '{' && trimmed[0] !== '[')) return null
  try {
    const parsed = JSON.parse(trimmed) as unknown
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return null
    }
    return parsed as Record<string, unknown>
  } catch {
    return null
  }
}

/** 从结果正文尝试解析 JSON（对象或数组）。 */
export function parseToolResultJson(result: string | undefined | null): unknown {
  if (!result || typeof result !== 'string') return null
  const trimmed = result.trim()
  if (!trimmed || (trimmed[0] !== '{' && trimmed[0] !== '[')) return null
  try {
    return JSON.parse(trimmed) as unknown
  } catch {
    return null
  }
}

function asNonEmptyString(value: unknown): string {
  return typeof value === 'string' && value.trim() ? value : ''
}

/** 从工具入参（对象或 JSON 字符串）取出非空 reason。 */
export function extractToolReason(input: unknown): string {
  if (input == null) return ''
  if (typeof input === 'string') {
    const obj = parseToolInputObject(input)
    return obj ? asNonEmptyString(obj.reason).replace(/\s+/g, ' ').trim() : ''
  }
  if (typeof input === 'object' && !Array.isArray(input)) {
    return asNonEmptyString((input as Record<string, unknown>).reason)
      .replace(/\s+/g, ' ')
      .trim()
  }
  return ''
}

/**
 * 工具列表折叠标题：有 reason 用 reason，否则用入参一行摘要，再否则 fallback。
 * 超长由 .chat-tool-title 按行宽 CSS 省略，这里不做字符截断。
 */
export function toolListTitle(input: unknown, fallback = ''): string {
  const reason = extractToolReason(input)
  if (reason) return reason
  if (typeof input === 'string' && input.trim()) {
    const fromInput = formatToolInputTitle(input)
    if (fromInput) return fromInput
  } else if (input && typeof input === 'object' && !Array.isArray(input)) {
    try {
      const fromInput = formatToolInputTitle(JSON.stringify(input))
      if (fromInput) return fromInput
    } catch {
      /* ignore */
    }
  }
  return String(fallback || '')
    .replace(/\s+/g, ' ')
    .trim()
}

/** 抽取 Bash / PowerShell 的 command 字段。 */
export function extractCommand(input: Record<string, unknown> | null): string {
  if (!input) return ''
  return asNonEmptyString(input.command)
}

/** 抽取文件类工具的路径（file_path 优先，其次 path）。 */
export function extractFilePath(input: Record<string, unknown> | null): string {
  if (!input) return ''
  return asNonEmptyString(input.file_path) || asNonEmptyString(input.path)
}

/** 抽取 Grep / Glob 的 pattern。 */
export function extractPattern(input: Record<string, unknown> | null): string {
  if (!input) return ''
  return asNonEmptyString(input.pattern)
}

type McpToolDisplayName = {
  server: string
  tool: string
  /** 顶栏短名：server/tool */
  shortName: string
  /** 完整 mcp__… 名 */
  fullName: string
}

/**
 * 解析 mcp__{server}__{tool} 显示名。
 * 工具段可含额外 `__`（保留原样）。
 */
export function parseMcpToolName(name: string): McpToolDisplayName {
  const fullName = typeof name === 'string' ? name.trim() : ''
  if (!fullName.startsWith('mcp__')) {
    return {
      server: '',
      tool: fullName,
      shortName: fullName || 'mcp',
      fullName: fullName || 'mcp',
    }
  }
  const rest = fullName.slice('mcp__'.length)
  const sep = rest.indexOf('__')
  if (sep <= 0) {
    return {
      server: rest || 'mcp',
      tool: '',
      shortName: rest || 'mcp',
      fullName,
    }
  }
  const server = rest.slice(0, sep)
  const tool = rest.slice(sep + 2)
  return {
    server,
    tool,
    shortName: tool ? `${server}/${tool}` : server,
    fullName,
  }
}

const KV_MAX_KEYS = 12
const KV_MAX_VALUE_LEN = 80

/**
 * 判断对象是否适合以 key-value 列表展示（键少、值短）。
 * 含长字符串 / 嵌套对象 / 数组则退回 JSON pre。
 */
export function isCompactKvObject(obj: Record<string, unknown> | null): boolean {
  if (!obj) return false
  const keys = Object.keys(obj)
  if (keys.length === 0 || keys.length > KV_MAX_KEYS) return false
  for (const key of keys) {
    const value = obj[key]
    if (value === null || value === undefined) continue
    const t = typeof value
    if (t === 'string') {
      if ((value as string).length > KV_MAX_VALUE_LEN) return false
      continue
    }
    if (t === 'number' || t === 'boolean') continue
    return false
  }
  return true
}

/** 将对象格式化为 KV 行；非标量值 JSON 化。 */
export function objectToKvEntries(
  obj: Record<string, unknown>,
): Array<{ key: string; value: string }> {
  return Object.keys(obj).map((key) => {
    const value = obj[key]
    if (value === null) return { key, value: 'null' }
    if (value === undefined) return { key, value: 'undefined' }
    if (typeof value === 'string') return { key, value }
    if (typeof value === 'number' || typeof value === 'boolean') {
      return { key, value: String(value) }
    }
    try {
      return { key, value: JSON.stringify(value) }
    } catch {
      return { key, value: String(value) }
    }
  })
}

const READABLE_RESULT_KEYS = [
  'errmsg',
  'message',
  'msg',
  'error',
  'actual_status',
  'status',
  'result',
]

/** 从 MCP/API 结果对象抽取优先展示的可读文案。 */
export function extractReadableResultText(value: unknown): string {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return ''
  const obj = value as Record<string, unknown>
  const parts: string[] = []
  for (const key of READABLE_RESULT_KEYS) {
    const v = obj[key]
    if (typeof v === 'string' && v.trim()) parts.push(v.trim())
  }
  return parts.join(' · ')
}

/** 截断单行摘要（从开头切，适合短标题）。 */
export function truncateSummary(text: string, maxLen = 120): string {
  const t = String(text || '').replace(/\s+/g, ' ').trim()
  if (t.length <= maxLen) return t
  return t.slice(0, maxLen) + '…'
}

/** 截断并保留尾部，避免长命令只看到工作区前缀。 */
export function truncateTail(text: string, maxLen = 120): string {
  const t = String(text || '').replace(/\s+/g, ' ').trim()
  if (t.length <= maxLen) return t
  if (maxLen <= 1) return '…'
  return '…' + t.slice(t.length - (maxLen - 1))
}

/**
 * 截断文件路径并保留尾部目录+文件名。
 * 从头切会把 worktree 收成 `.../agent-workspace/project`。
 */
export function truncatePath(path: string, maxLen = 120): string {
  const t = String(path || '')
    .replace(/\\/g, '/')
    .replace(/\s+/g, ' ')
    .trim()
  if (t.length <= maxLen) return t
  const parts = t.split('/').filter((p) => p !== '')
  if (parts.length === 0) return truncateTail(t, maxLen)
  let out = parts[parts.length - 1]
  for (let i = parts.length - 2; i >= 0; i--) {
    const next = parts[i] + '/' + out
    if (next.length + 2 > maxLen) break
    out = next
  }
  return '…/' + out
}

const TITLE_PREFERRED_KEYS = [
  'action',
  'title',
  'nodeId',
  'command',
  'pattern',
  'file_path',
  'path',
  'prompt',
  'description',
  'query',
  'url',
  'skill',
] as const

/**
 * 展开区完整入参正文：可解析则 pretty JSON，否则原样。
 */
export function formatToolInputBody(
  input: string | undefined | null,
): string {
  if (!input || typeof input !== 'string') return ''
  const trimmed = input.trim()
  if (!trimmed) return ''
  if (trimmed[0] !== '{' && trimmed[0] !== '[') return trimmed
  try {
    return JSON.stringify(JSON.parse(trimmed) as unknown, null, 2)
  } catch {
    return trimmed
  }
}

/**
 * 将工具入参格式化为悬浮全文（单行、不截断）。
 * 优先关键字段 / 紧凑 KV，否则压缩 JSON。
 */
export function formatToolInputTitle(
  input: string | undefined | null,
): string {
  if (!input || typeof input !== 'string') return ''
  const obj = parseToolInputObject(input)
  if (!obj) return input.replace(/\s+/g, ' ').trim()
  // Shell：只展示 command，避免与 description/title 拼成两段相同命令。
  const command = asNonEmptyString(obj.command)
  if (command) return command.replace(/\s+/g, ' ').trim()
  if (isCompactKvObject(obj)) {
    return objectToKvEntries(obj)
      .map((e) => `${e.key}=${e.value}`)
      .join(', ')
  }
  const parts: string[] = []
  for (const key of TITLE_PREFERRED_KEYS) {
    if (key === 'command') continue
    const v = obj[key]
    if (typeof v === 'string' && v) parts.push(v)
  }
  for (const arrKey of ['args', 'files']) {
    const v = obj[arrKey]
    if (Array.isArray(v) && v.every((x) => typeof x === 'string')) {
      parts.push(v.join(' '))
    }
  }
  const preferred = parts.join(' ').replace(/\s+/g, ' ').trim()
  if (preferred) return preferred
  try {
    return JSON.stringify(obj)
  } catch {
    return input.replace(/\s+/g, ' ').trim()
  }
}
