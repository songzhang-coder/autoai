/**
 * 助手 REST：一人多条，每条绑定一条活着的会话。岗位职责写入 PROMPT_SESSION_RULES；PROMPT_BASELINE 由后端写入。
 * 主 bot 模型写入 LLM_PROVIDER_ID；长任务模型池写入 LLM_SUBTASK_PROVIDER_ID（多选轮询）。
 *
 *   GET    /api/bots
 *   POST   /api/bots  body { title?, duty?, avatarUrl?, modelProviderId?, subtaskModelProviderIds? }
 *   GET    /api/bots/{id}
 *   PATCH  /api/bots/{id}  body { title?, duty?, status?, nextWakeAt?, wakeText?, avatarUrl?, modelProviderId?, subtaskModelProviderIds? }
 *   POST   /api/bots/{id}/workspace/migrate  body { workspaceDevice, workspaceDeviceLabel? }
 *   DELETE /api/bots/{id}
 */

import { httpOriginForApi, parseApiList, parseApiResponse } from '@/shared/api'

export type BotTask = {
  sessionId: string
  title: string
  status?: string
  createdAt?: string
  updatedAt?: string
  /** 开始时间（与 createdAt 同口径）。 */
  startedAt?: string
  /** 结束时间；进行中为空。 */
  endedAt?: string
  /** 耗时毫秒：落盘 activeDurationMs。 */
  durationMs?: number
  /** 落盘累计 token。 */
  totalTokens?: number
  /** 文件变更新增行。 */
  additions?: number
  /** 文件变更删除行。 */
  deletions?: number
  /** 改动过的文件数。 */
  changedFiles?: number
  running?: boolean
}

export type BotListItem = {
  id: string
  userId?: string
  title: string
  sessionId?: string
  duty?: string
  modelProviderId?: string
  /** 长任务模型池；新建长任务按顺序轮询。 */
  subtaskModelProviderIds?: string[]
  status?: string
  nextWakeAt?: string
  wakeText?: string
  /** 分块唤醒词：assistant / 插件通道名 / task:<id> → 正文。 */
  wakeBlocks?: Record<string, string>
  /** 站立 cron 唤醒（开轮保留）。 */
  wakeCron?: BotWakeCronEntry[]
  avatarUrl?: string
  workspaceDevice?: string
  workspaceDeviceLabel?: string
  /** 绑定的 channel 插槽：全局 id `plugin/slotId`。 */
  channelSlots?: string[]
  /** 绑定的唤醒插槽：全局 id `plugin/slotId`。 */
  wakeSlots?: string[]
  /** 快速模式：本尊主会话走 Realtime 文本追加；默认 false。 */
  fastMode?: boolean
  /** 服务端：岗位工作环境迁移进行中 */
  migrating?: boolean
  createdAt?: string
  updatedAt?: string
  tasks?: BotTask[]
}

export type BotWakeBlock = { key: string; label: string; text: string }

export type BotWakeCronEntry = {
  id: string
  expr: string
  tz?: string
  text?: string
}

export type BotWakeParts = {
  when: string
  text: string
  blocks: BotWakeBlock[]
  cron: BotWakeCronEntry[]
}

export type BotPatch = {
  title?: string
  duty?: string
  status?: string
  nextWakeAt?: string
  wakeText?: string
  wakeCron?: BotWakeCronEntry[]
  avatarUrl?: string
  modelProviderId?: string
  subtaskModelProviderIds?: string[]
  channelSlots?: string[]
  wakeSlots?: string[]
  fastMode?: boolean
}

function apiUrl(path: string): string {
  return new URL(path, httpOriginForApi() + '/').toString()
}

export function botIdOf(item: BotListItem): string {
  return String(item?.id ?? '').trim()
}

export function botSessionIdOf(item: BotListItem): string {
  return String(item?.sessionId ?? '').trim()
}

/** 会话所属助手：本尊 sessionId，或长任务 sessionId。 */
export function botIdForSession(
  bots: readonly BotListItem[] | null | undefined,
  sessionId: string,
): string {
  const sid = String(sessionId || '').trim()
  if (!sid || !bots?.length) return ''
  for (const row of bots) {
    if (botSessionIdOf(row) === sid) return botIdOf(row)
  }
  for (const row of bots) {
    if (botTasksOf(row).some((task) => task.sessionId === sid)) return botIdOf(row)
  }
  return ''
}

export function botListTitle(item: BotListItem): string {
  const title = String(item?.title ?? '').trim()
  return title || '助手'
}

export function botDutyOf(item: BotListItem): string {
  return String(item?.duty ?? '')
}

export function botAvatarOf(item: BotListItem): string {
  return String(item?.avatarUrl ?? '').trim()
}

export function botModelProviderIdOf(item: BotListItem): string {
  return String(item?.modelProviderId ?? '').trim()
}


export function botSubtaskModelProviderIdsOf(item: BotListItem): string[] {
  const raw = item?.subtaskModelProviderIds
  if (!Array.isArray(raw)) return []
  const out: string[] = []
  const seen = new Set<string>()
  for (const row of raw) {
    const id = String(row ?? '').trim()
    if (!id || seen.has(id)) continue
    seen.add(id)
    out.push(id)
  }
  return out
}

export function botWorkspaceDeviceOf(item: BotListItem): string {
  return String(item?.workspaceDevice ?? '').trim()
}

export function botWorkspaceDeviceLabelOf(item: BotListItem): string {
  return String(item?.workspaceDeviceLabel ?? '').trim()
}

export function botChannelSlotsOf(item: BotListItem): string[] {
  const raw = item?.channelSlots
  if (!Array.isArray(raw)) return []
  const out: string[] = []
  const seen = new Set<string>()
  for (const row of raw) {
    const id = String(row ?? '').trim()
    if (!id || seen.has(id)) continue
    seen.add(id)
    out.push(id)
  }
  return out
}

export function botWakeSlotsOf(item: BotListItem): string[] {
  const raw = item?.wakeSlots
  if (!Array.isArray(raw)) return []
  const out: string[] = []
  const seen = new Set<string>()
  for (const row of raw) {
    const id = String(row ?? '').trim()
    if (!id || seen.has(id)) continue
    seen.add(id)
    out.push(id)
  }
  return out
}

export function botStatusOf(item: BotListItem): string {
  return String(item?.status ?? '').trim() || 'running'
}

export function botPaused(item: BotListItem): boolean {
  return botStatusOf(item) === 'paused'
}

export function botTasksOf(item: BotListItem | null | undefined): BotTask[] {
  return normalizeTasks(item?.tasks)
}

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

function normalizeTasks(raw: unknown): BotTask[] {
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

function normalizeBot(body: BotListItem, fallbackId = ''): BotListItem {
  return {
    ...body,
    id: botIdOf(body) || fallbackId,
    title: botListTitle(body),
    sessionId: botSessionIdOf(body),
    duty: botDutyOf(body),
    modelProviderId: botModelProviderIdOf(body),
    subtaskModelProviderIds: botSubtaskModelProviderIdsOf(body),
    workspaceDevice: botWorkspaceDeviceOf(body),
    workspaceDeviceLabel: botWorkspaceDeviceLabelOf(body),
    channelSlots: botChannelSlotsOf(body),
    wakeSlots: botWakeSlotsOf(body),
    fastMode: Boolean(body?.fastMode),
    status: botStatusOf(body),
    migrating: !!body?.migrating,
    nextWakeAt: String(body?.nextWakeAt ?? '').trim(),
    wakeText: String(body?.wakeText ?? '').trim(),
    wakeBlocks: normalizeWakeBlocks(body?.wakeBlocks, String(body?.wakeText ?? '').trim()),
    wakeCron: normalizeWakeCron(body?.wakeCron),
    avatarUrl: botAvatarOf(body),
    tasks: normalizeTasks(body?.tasks),
  }
}

function normalizeWakeCron(raw: unknown): BotWakeCronEntry[] {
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

export type BotWorkspaceMigrateResult = {
  workspaceDevice: string
  workspaceDeviceLabel: string
  filesCopied: number
  sessionIds: string[]
}

/** 把助手岗位沙箱与 MEMORY 迁到目标工作环境，并改本尊与名下会话绑定。 */
export async function migrateBotWorkspace(
  id: string,
  workspaceDevice: string,
  workspaceDeviceLabel?: string,
): Promise<BotWorkspaceMigrateResult> {
  const botId = String(id || '').trim()
  const device = String(workspaceDevice || '').trim()
  if (!botId) throw new Error('botId 为空')
  if (!device) throw new Error('workspaceDevice 为空')
  const label = String(workspaceDeviceLabel || '').trim()
  const res = await fetch(
    apiUrl('/api/bots/' + encodeURIComponent(botId) + '/workspace/migrate'),
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      credentials: 'include',
      body: JSON.stringify({
        workspaceDevice: device,
        workspaceDeviceLabel: label,
      }),
    },
  )
  const body = await parseApiResponse<{
    workspaceDevice?: string
    workspaceDeviceLabel?: string
    filesCopied?: number
    sessionIds?: string[]
  }>(res)
  return {
    workspaceDevice: String(body?.workspaceDevice || device).trim() || device,
    workspaceDeviceLabel: String(body?.workspaceDeviceLabel || label || device).trim() || device,
    filesCopied: Number(body?.filesCopied || 0),
    sessionIds: Array.isArray(body?.sessionIds)
      ? body.sessionIds.map((sid) => String(sid || '').trim()).filter(Boolean)
      : [],
  }
}

function normalizeWakeBlocks(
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

export async function fetchBotList(): Promise<BotListItem[]> {
  const { items } = await parseApiList<BotListItem>(
    await fetch(apiUrl('/api/bots'), { credentials: 'include' }),
  )
  return items.map((item) => normalizeBot(item))
}

export async function fetchBot(id: string): Promise<BotListItem> {
  const botId = String(id || '').trim()
  if (!botId) throw new Error('botId 为空')
  const res = await fetch(apiUrl('/api/bots/' + encodeURIComponent(botId)), {
    credentials: 'include',
  })
  const body = await parseApiResponse<BotListItem>(res)
  const got = botIdOf(body)
  if (!got) throw new Error('未返回助手 id')
  return normalizeBot(body, got)
}

export async function createBot(
  patch: {
    title?: string
    duty?: string
    avatarUrl?: string
    modelProviderId?: string
    subtaskModelProviderIds?: string[]
    workspaceDevice: string
    workspaceDeviceLabel?: string
    channelSlots?: string[]
    wakeSlots?: string[]
  },
): Promise<BotListItem> {
  const device = String(patch.workspaceDevice || '').trim()
  if (!device) throw new Error('请选择工作环境')
  const label = String(patch.workspaceDeviceLabel || '').trim() || device
  const res = await fetch(apiUrl('/api/bots'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    credentials: 'include',
    body: JSON.stringify({
      title: String(patch.title || '').trim(),
      duty: String(patch.duty || '').trim(),
      avatarUrl: String(patch.avatarUrl || '').trim(),
      modelProviderId: String(patch.modelProviderId || '').trim(),
      subtaskModelProviderIds: botSubtaskModelProviderIdsOf({
        id: '',
        title: '',
        subtaskModelProviderIds: patch.subtaskModelProviderIds,
      }),
      workspaceDevice: device,
      workspaceDeviceLabel: label,
      channelSlots: botChannelSlotsOf({
        id: '',
        title: '',
        channelSlots: patch.channelSlots,
      }),
      wakeSlots: botWakeSlotsOf({
        id: '',
        title: '',
        wakeSlots: patch.wakeSlots,
      }),
    }),
  })
  const body = await parseApiResponse<BotListItem>(res)
  const got = botIdOf(body)
  if (!got) throw new Error('未返回助手 id')
  return normalizeBot(body, got)
}

export async function deleteBot(id: string): Promise<void> {
  const botId = String(id || '').trim()
  if (!botId) throw new Error('botId 为空')
  const res = await fetch(apiUrl('/api/bots/' + encodeURIComponent(botId)), {
    method: 'DELETE',
    credentials: 'include',
  })
  await parseApiResponse(res)
}

export async function updateBot(id: string, patch: BotPatch): Promise<BotListItem> {
  const botId = String(id || '').trim()
  if (!botId) throw new Error('botId 为空')
  const bodyPatch: BotPatch = {}
  if (patch.title !== undefined) bodyPatch.title = String(patch.title || '').trim()
  if (patch.duty !== undefined) bodyPatch.duty = String(patch.duty || '').trim()
  if (patch.status !== undefined) bodyPatch.status = String(patch.status || '').trim()
  if (patch.nextWakeAt !== undefined) bodyPatch.nextWakeAt = String(patch.nextWakeAt || '').trim()
  if (patch.wakeText !== undefined) bodyPatch.wakeText = String(patch.wakeText || '').trim()
  if (patch.wakeCron !== undefined) bodyPatch.wakeCron = normalizeWakeCron(patch.wakeCron)
  if (patch.avatarUrl !== undefined) bodyPatch.avatarUrl = String(patch.avatarUrl || '').trim()
  if (patch.modelProviderId !== undefined) {
    bodyPatch.modelProviderId = String(patch.modelProviderId || '').trim()
  }
  if (patch.subtaskModelProviderIds !== undefined) {
    bodyPatch.subtaskModelProviderIds = botSubtaskModelProviderIdsOf({
      id: '',
      title: '',
      subtaskModelProviderIds: patch.subtaskModelProviderIds,
    })
  }
  if (patch.channelSlots !== undefined) {
    bodyPatch.channelSlots = botChannelSlotsOf({
      id: '',
      title: '',
      channelSlots: patch.channelSlots,
    })
  }
  if (patch.wakeSlots !== undefined) {
    bodyPatch.wakeSlots = botWakeSlotsOf({
      id: '',
      title: '',
      wakeSlots: patch.wakeSlots,
    })
  }
  if (patch.fastMode !== undefined) {
    bodyPatch.fastMode = Boolean(patch.fastMode)
  }
  const res = await fetch(apiUrl('/api/bots/' + encodeURIComponent(botId)), {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    credentials: 'include',
    body: JSON.stringify(bodyPatch),
  })
  const body = await parseApiResponse<BotListItem>(res)
  return normalizeBot(body, botId)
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
