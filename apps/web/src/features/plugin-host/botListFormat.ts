import type {
  BotListItem,
  BotTask,
  BotWakeBlock,
  BotWakeCronEntry,
  BotWakeParts,
} from './botListApi'

/** 长任务列表：运行中排在前面，同组内保持原顺序（创建时间新到旧）。 */
export function orderLongTasks(tasks: readonly BotTask[]): BotTask[] {
  const running: BotTask[] = []
  const rest: BotTask[] = []
  for (const task of tasks) {
    if (task.running) running.push(task)
    else rest.push(task)
  }
  if (running.length === 0 || rest.length === 0) return tasks as BotTask[]
  return [...running, ...rest]
}

export function normalizeTasks(raw: unknown): BotTask[] {
  if (!Array.isArray(raw)) return []
  const out: BotTask[] = []
  for (const item of raw) {
    if (!item || typeof item !== 'object') continue
    const row = item as Record<string, unknown>
    const sessionId = String(row.sessionId ?? '').trim()
    if (!sessionId) continue
    const startedAt =
      String(row.startedAt ?? '').trim() || String(row.createdAt ?? '').trim()
    out.push({
      sessionId,
      title: String(row.title ?? '').trim(),
      status: String(row.status ?? '').trim(),
      createdAt: String(row.createdAt ?? '').trim(),
      updatedAt: String(row.updatedAt ?? '').trim(),
      startedAt,
      endedAt: String(row.endedAt ?? '').trim(),
      durationMs: nonNegInt(row.durationMs),
      totalTokens: nonNegInt(row.totalTokens),
      additions: nonNegInt(row.additions),
      deletions: nonNegInt(row.deletions),
      changedFiles: nonNegInt(row.changedFiles),
      running: !!row.running,
    })
  }
  return out
}

export function normalizeWakeCron(raw: unknown): BotWakeCronEntry[] {
  if (!Array.isArray(raw)) return []
  const out: BotWakeCronEntry[] = []
  const seen = new Set<string>()
  for (const item of raw) {
    if (!item || typeof item !== 'object') continue
    const row = item as Record<string, unknown>
    const id = String(row.id ?? '').trim() || 'default'
    const expr = String(row.expr ?? '').trim()
    if (!expr || seen.has(id)) continue
    seen.add(id)
    out.push({
      id,
      expr,
      tz: String(row.tz ?? '').trim() || undefined,
      text: String(row.text ?? '').trim() || undefined,
    })
  }
  return out
}

export function wakeCronOf(bot: BotListItem | null | undefined): BotWakeCronEntry[] {
  return normalizeWakeCron(bot?.wakeCron)
}

export function normalizeWakeBlocks(
  raw: Record<string, string> | undefined,
  wakeText: string,
): Record<string, string> {
  const out: Record<string, string> = {}
  if (raw && typeof raw === 'object') {
    for (const [key, value] of Object.entries(raw)) {
      const k = String(key || '').trim()
      const v = String(value || '').trim()
      if (k && v) out[k] = v
    }
  }
  if (Object.keys(out).length) return out
  if (wakeText) out.assistant = wakeText
  return out
}

/** 块 key → 面板展示名。 */
export function wakeBlockLabel(key: string): string {
  const k = String(key || '').trim()
  if (k === 'assistant') return '助手'
  if (k === 'session') return '会话'
  if (k.startsWith('task:')) return '长任务'
  return k || '未知'
}

export function wakeBlocksOf(bot: BotListItem | null | undefined): BotWakeBlock[] {
  const blocks = bot?.wakeBlocks || normalizeWakeBlocks(undefined, String(bot?.wakeText || '').trim())
  const keys = Object.keys(blocks).sort((a, b) => {
    if (a === 'assistant') return -1
    if (b === 'assistant') return 1
    return a.localeCompare(b)
  })
  return keys
    .map((key) => ({ key, label: wakeBlockLabel(key), text: String(blocks[key] || '').trim() }))
    .filter((row) => row.text)
}

function nonNegInt(value: unknown): number {
  const n = typeof value === 'number' ? value : Number(value)
  if (!Number.isFinite(n) || n <= 0) return 0
  return Math.floor(n)
}

function pad2(n: number): string {
  return String(n).padStart(2, '0')
}

/** 耗时紧凑展示：45s / 12m 3s / 1h 05m。 */
export function formatDurationMs(ms: number): string {
  const total = Math.max(0, Math.floor(Number(ms) || 0))
  if (total < 1000) return total > 0 ? '<1s' : '0s'
  const sec = Math.floor(total / 1000)
  if (sec < 60) return `${sec}s`
  const min = Math.floor(sec / 60)
  const remSec = sec % 60
  if (min < 60) return remSec ? `${min}m ${remSec}s` : `${min}m`
  const hour = Math.floor(min / 60)
  const remMin = min % 60
  return remMin ? `${hour}h ${pad2(remMin)}m` : `${hour}h`
}

/** 本地时间：`10/23 09:37`；跨年带年份。 */
export function formatWakeAt(iso: string): string {
  const raw = String(iso || '').trim()
  if (!raw) return ''
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return raw
  const now = new Date()
  const date = `${d.getMonth() + 1}/${d.getDate()}`
  const clock = `${pad2(d.getHours())}:${pad2(d.getMinutes())}`
  const year = d.getFullYear() !== now.getFullYear() ? `${d.getFullYear()}/` : ''
  return `${year}${date} ${clock}`
}

function formatFutureWakeAt(iso: string): string {
  const raw = String(iso || '').trim()
  if (!raw) return ''
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return formatWakeAt(raw)
  if (d.getTime() <= Date.now()) return ''
  return formatWakeAt(raw)
}

/** 已登记且尚未到期的下次唤醒（圆环入口与展开面板共用）。 */
export function formatBotWakeParts(bot: BotListItem | null): BotWakeParts | null {
  if (!bot) return null
  const blocks = wakeBlocksOf(bot)
  const cron = wakeCronOf(bot)
  const text = String(bot.wakeText || '').trim() || blocks.map((b) => b.text).join('\n')
  const when = formatFutureWakeAt(String(bot.nextWakeAt || '').trim())
  if (!when && !text && !blocks.length && !cron.length) return null
  return { when, text, blocks, cron }
}

/** 圆环填充：越接近醒来越高；仅有正文无时间时给可见底量。 */
export function wakeRingPercentage(bot: BotListItem | null): number | null {
  if (!bot) return null
  const parts = formatBotWakeParts(bot)
  if (!parts) return null
  const raw = String(bot.nextWakeAt || '').trim()
  if (!raw) return parts.blocks.length || parts.text ? 40 : null
  const due = new Date(raw).getTime()
  if (Number.isNaN(due)) return 40
  const left = due - Date.now()
  if (left <= 0) return 100
  const day = 24 * 60 * 60 * 1000
  return Math.max(8, Math.min(100, Math.round((1 - Math.min(left, day) / day) * 100)))
}

/**
 * 长任务的状态文案：跑着的写进行中，失败写失败，已结束的带上建立时刻。
 * 时间线按创建时间排序，这里的日期也用创建时间，与行位置一致。
 */
export function formatBotTaskState(
  task: BotTask | null | undefined,
  options: { stopping?: boolean } = {},
): string {
  if (!task) return ''
  if (options.stopping) return '正在停止'
  if (task.running) return '进行中'
  const created = formatWakeAt(String(task.createdAt || '').trim())
  const state = String(task.status || '').trim() === 'failed' ? '失败' : '已结束'
  return created ? `${state} · ${created} 创建` : state
}
