/** 服务端下发的 Context 占用（progress / terminal / meta / replay / context API）。 */
export type ContextUsageCategory = {
  id: string
  name: string
  tokens: number
  color: string
}

export type ContextUsage = {
  totalTokens: number
  rawMaxTokens: number
  percentage: number
  categories: ContextUsageCategory[]
}

function num(value: unknown): number {
  const n = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(n) ? n : 0
}

function rec(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' ? (value as Record<string, unknown>) : {}
}

/** 会话未写 AGENTLOOP_CONTEXT_WINDOW 时的展示回退；与后端 DefaultModelContextWindow 对齐。 */
export const DEFAULT_CONTEXT_WINDOW_TOKENS = 1_000_000

/** 从信封 data 解析 contextUsage；缺字段时返回 null。 */
export function parseContextUsage(raw: unknown): ContextUsage | null {
  const row = rec(raw)
  const totalTokens = num(row.totalTokens)
  const rawMaxTokens = num(row.rawMaxTokens) > 0 ? num(row.rawMaxTokens) : DEFAULT_CONTEXT_WINDOW_TOKENS
  const percentage = num(row.percentage)
  const categories: ContextUsageCategory[] = []
  const list = Array.isArray(row.categories) ? row.categories : []
  for (const item of list) {
    const cat = rec(item)
    const name = String(cat.name || '').trim()
    const tokens = num(cat.tokens)
    const color = String(cat.color || '').trim()
    const id = String(cat.id || name).trim()
    if (!name || tokens <= 0) continue
    categories.push({ id, name, tokens, color: color || 'var(--muted)' })
  }
  if (totalTokens <= 0 && num(row.rawMaxTokens) <= 0 && percentage <= 0 && !categories.length) {
    return null
  }
  return {
    totalTokens,
    rawMaxTokens,
    percentage,
    categories,
  }
}

export function formatContextPercent(usage: ContextUsage | null): string {
  if (!usage) return '—'
  const p = usage.percentage
  const text = Number.isInteger(p) ? String(p) : p.toFixed(1)
  return `${text}%`
}

/** 紧凑 token 展示：480 / 3.1K / 204.9K */
export function formatTokenCount(tokens: number): string {
  const n = Math.max(0, Math.round(tokens))
  if (n < 1000) return String(n)
  const k = n / 1000
  return `${k.toFixed(1).replace(/\.0$/, '')}K`
}

/** 分项相对窗口上限的占比：0.2% / 80% / <0.1% */
export function formatSharePercent(tokens: number, maxTokens: number): string {
  if (maxTokens <= 0 || tokens <= 0) return '0%'
  const p = (tokens / maxTokens) * 100
  if (p < 0.1) return '<0.1%'
  const text = p < 100 ? p.toFixed(1) : String(Math.round(p))
  return `${text.replace(/\.0$/, '')}%`
}
