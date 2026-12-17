import type {
  ChatTimelineMessage,
  ChatTimelineSnapshot,
  ChatTimelineTool,
  ChatTimelineUnit,
} from '@/features/chat/timelineTypes'
import type { BotTask } from '../botListApi'

/** 岗位时间线一条气泡：user / bot / notice。 */
export type BotTimelineEntry = {
  id: string
  kind: 'user' | 'bot' | 'notice'
  title: string
  lead: string
  outcome: string
  toolCount: number
  recallable: boolean
  pending: boolean
  live: boolean
  at: string
  units: ChatTimelineUnit[]
  /** 含首条；点开详情用。服务端轨摘要自带。 */
  from?: string
  /** 下一条气泡首条（不含）；空表示到页末。 */
  before?: string
}

/** 岗位轨 API 摘要一行。 */
export type BotRailSummary = {
  id: string
  kind: BotTimelineEntry['kind'] | 'beat' | 'work'
  title: string
  lead: string
  outcome: string
  toolCount: number
  at: string
  from: string
  before: string
}

function normalizeRailKind(kind: string): BotTimelineEntry['kind'] | null {
  const k = String(kind || '').trim()
  if (k === 'user' || k === 'bot' || k === 'notice') return k
  // 旧轨兼容：beat→notice，work→bot
  if (k === 'beat') return 'notice'
  if (k === 'work') return 'bot'
  return null
}

/** 把服务端轨摘要收成前端行（详情 units 点开再拉）。 */
export function entriesFromBotRail(summaries: readonly BotRailSummary[]): BotTimelineEntry[] {
  const out: BotTimelineEntry[] = []
  for (const row of summaries || []) {
    const kind = normalizeRailKind(row.kind)
    if (!kind) continue
    out.push({
      id: String(row.id || ''),
      kind,
      title: String(row.title || ''),
      lead: String(row.lead || ''),
      outcome: String(row.outcome || ''),
      toolCount: Number(row.toolCount) || 0,
      recallable: false,
      pending: false,
      live: false,
      at: String(row.at || ''),
      units: [],
      from: String(row.from || ''),
      before: String(row.before || ''),
    })
  }
  return out
}

export function firstLine(text: string, max = 88): string {
  const line = String(text || '')
    .trim()
    .split(/\n/)[0] || ''
  if (line.length <= max) return line
  return line.slice(0, Math.max(1, max - 1)) + '…'
}

const STANDING_WAKE = '继续岗位职责'

/** 岗位醒来正文（summary 丢 beat 时收成短签的兜底）。 */
export function looksLikeWakePrompt(text: string): boolean {
  const raw = String(text || '').trim()
  if (!raw) return false
  if (raw === STANDING_WAKE || raw === `${STANDING_WAKE}。`) return true
  if (raw.startsWith(`${STANDING_WAKE}\n`)) return true
  return raw.includes('本轮焦点：')
}

/** 醒来短签副文：有本轮焦点则露焦点，否则露岗位续跑句。 */
export function wakeFocusLead(text: string): string {
  const raw = String(text || '').trim()
  if (!raw) return STANDING_WAKE
  const pref = '本轮焦点：'
  const at = raw.indexOf(pref)
  if (at >= 0) return raw.slice(at + pref.length).trim()
  if (raw === STANDING_WAKE || raw === `${STANDING_WAKE}。`) return STANDING_WAKE
  if (raw.startsWith(`${STANDING_WAKE}\n`)) {
    return raw.slice(STANDING_WAKE.length).replace(/^\s*。?\s*/, '').trim() || STANDING_WAKE
  }
  return raw
}

/** beat 气泡 lead：开工空；Resume 整段；Wake 用焦点。 */
export function beatNoticeLead(label: string, text: string): string {
  const title = String(label || '').trim()
  if (title === '开工') return ''
  if (title === 'Resume') return firstLine(text)
  return firstLine(wakeFocusLead(text))
}

const UUID_RE =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

/** 主轨展示文案：去掉 markdown 噪音，UUID 收短。 */
export function railDisplayText(text: string, max = 96): string {
  let s = String(text || '')
  s = s.replace(/!\[[^\]]*\]\([^)]*\)/g, ' ')
  s = s.replace(/!\[[^\]]*\]/g, ' ')
  s = s.replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
  s = s.replace(/[`*_~]+/g, ' ')
  s = s.replace(/\s+/g, ' ').trim()
  if (!s) return ''
  if (UUID_RE.test(s)) return s.slice(0, 8) + '…'
  return firstLine(s, max)
}

export function shortSessionId(id: string): string {
  const s = String(id || '').trim()
  if (!s) return ''
  return s.length > 8 ? s.slice(0, 8) : s
}

/** 长任务主文：没有可读标题时不把整段 UUID 铺满一行。 */
export function taskRailLead(task: Pick<BotTask, 'title' | 'sessionId'>): string {
  const title = String(task.title || '').trim()
  if (!title || UUID_RE.test(title) || title === task.sessionId) return '未命名长任务'
  return railDisplayText(title)
}

export function flattenTimelineUnits(snapshot: ChatTimelineSnapshot): ChatTimelineUnit[] {
  const out: ChatTimelineUnit[] = []
  for (const block of snapshot.blocks) {
    out.push(...block.units)
  }
  return out
}

export function flattenEntryTools(units: ChatTimelineUnit[]): ChatTimelineTool[] {
  const out: ChatTimelineTool[] = []
  for (const unit of units) {
    if (unit.kind === 'tool') out.push(unit)
    if (unit.kind === 'toolGroup') {
      out.push(...unit.hidden, unit.last)
    }
  }
  return out
}

export function entryMessages(units: ChatTimelineUnit[], type: ChatTimelineMessage['type']): ChatTimelineMessage[] {
  return units.filter(
    (unit): unit is ChatTimelineMessage => unit.kind === 'message' && unit.type === type,
  )
}

function startEntry(
  kind: BotTimelineEntry['kind'],
  title: string,
  lead: string,
  unit: ChatTimelineUnit,
  pending = false,
): BotTimelineEntry {
  return {
    id: '',
    kind,
    title,
    lead: firstLine(lead),
    outcome: '',
    toolCount: 0,
    recallable: unit.kind === 'message' && unit.recallable === true,
    pending,
    live: false,
    at: unit.kind === 'message' ? String(unit.at || '').trim() : '',
    units: [unit],
  }
}

function absorbTools(entry: BotTimelineEntry, unit: ChatTimelineUnit): void {
  entry.units.push(unit)
  if (unit.kind === 'tool') entry.toolCount += 1
  if (unit.kind === 'toolGroup') entry.toolCount += unit.hidden.length + 1
}

/** 把会话快照收成 IM 气泡（与服务端 ProjectBotRail 对齐）：每段助手正文一颗泡。 */
export function projectBotEntries(
  snapshot: ChatTimelineSnapshot,
  live = false,
): BotTimelineEntry[] {
  const entries: BotTimelineEntry[] = []
  let current: BotTimelineEntry | null = null
  const push = () => {
    if (!current) return
    entries.push(current)
    current = null
  }

  for (const unit of flattenTimelineUnits(snapshot)) {
    if (unit.kind === 'message' && unit.type === 'beat') {
      push()
      current = startEntry(
        'notice',
        unit.label || 'Wake',
        beatNoticeLead(unit.label || '', unit.text),
        unit,
      )
      continue
    }
    if (unit.kind === 'message' && unit.type === 'user') {
      if (looksLikeWakePrompt(unit.text)) {
        push()
        current = startEntry(
          'notice',
          'Wake',
          beatNoticeLead('Wake', unit.text),
          unit,
          unit.pending,
        )
        continue
      }
      push()
      current = startEntry('user', '你', unit.text, unit, unit.pending)
      continue
    }
    if (unit.kind === 'message' && (unit.type === 'system' || unit.type === 'source')) {
      push()
      current = startEntry(
        'notice',
        unit.type === 'system' ? '系统' : '来源',
        unit.text,
        unit,
      )
      continue
    }

    if (unit.kind === 'message' && unit.type === 'assistant' && unit.text.trim()) {
      // 每段正文一颗泡；若当前泡只有工具尚无正文，正文落在这颗上。
      if (current?.kind === 'bot' && !current.lead.trim()) {
        current.lead = firstLine(unit.text)
        current.units.push(unit)
        if (unit.recallable) current.recallable = true
        if (!current.at) {
          const at = String(unit.at || '').trim()
          if (at) current.at = at
        }
      } else {
        push()
        current = startEntry('bot', '', unit.text, unit)
      }
      continue
    }

    const hasTools = unit.kind === 'tool' || unit.kind === 'toolGroup'
    if (!hasTools) continue
    // 工具挂在当前正文泡；尚无正文时先开一颗空泡（页首残段）。
    if (!current || current.kind !== 'bot') {
      push()
      current = startEntry('bot', '', '', unit)
      current.units = []
    }
    absorbTools(current, unit)
  }

  if (snapshot.pendingEcho) {
    push()
    current = startEntry('user', '你', snapshot.pendingEcho.text, snapshot.pendingEcho, true)
  }
  push()

  for (let i = 0; i < entries.length; i++) {
    const entry = entries[i]
    entry.id = `${entry.kind}-${i}-${entry.title}-${entry.lead.slice(0, 24)}`
  }
  if (live && entries.length) {
    const last = entries[entries.length - 1]
    if (last.kind === 'bot' || last.kind === 'user') last.live = true
  }
  return entries
}

/** 助手尚未吐字时的占位气泡：右侧用户开口后立刻出现，挂「进行中」。 */
export function liveBotPlaceholder(): BotTimelineEntry {
  return {
    id: 'live-bot-pending',
    kind: 'bot',
    title: '',
    lead: '',
    outcome: '',
    toolCount: 0,
    recallable: false,
    pending: false,
    live: true,
    at: '',
    units: [],
  }
}

/** 回合边界：你开口或调度短签（开工/醒来/恢复）。 */
function isTurnBoundary(entry: BotTimelineEntry): boolean {
  return entry.kind === 'user' || entry.kind === 'notice'
}

/**
 * 从直播投影里切出要叠到轨尾的尖端：从「最后一条用户或醒来短签」起。
 * 开口/醒来立刻出新边界气泡；助手还没回时追加一条 live bot 占位。
 */
export function liveBotTipEntries(
  all: readonly BotTimelineEntry[],
  live: boolean,
): BotTimelineEntry[] {
  let start = -1
  for (let i = all.length - 1; i >= 0; i--) {
    if (isTurnBoundary(all[i])) {
      start = i
      break
    }
  }
  if (start < 0) {
    if (!live) return []
    const lastBot = [...all].reverse().find((entry) => entry.kind === 'bot')
    return lastBot ? [{ ...lastBot, live: true }] : [liveBotPlaceholder()]
  }
  const slice = all.slice(start).map((entry) =>
    entry.kind === 'bot' ? { ...entry, live: true } : { ...entry, live: false },
  )
  if (live && !slice.some((entry) => entry.kind === 'bot')) {
    slice.push(liveBotPlaceholder())
  }
  return slice
}

function withLiveTipTail(
  entries: BotTimelineEntry[],
  live: boolean,
): BotTimelineEntry[] {
  if (!live || !entries.length) return entries
  const last = entries[entries.length - 1]
  if (last.kind === 'bot') {
    entries[entries.length - 1] = { ...last, live: true }
    return entries
  }
  if (isTurnBoundary(last)) entries.push(liveBotPlaceholder())
  return entries
}

/**
 * 聊天展示：历史轨后面直接接本轮 tip（醒来/你/助手正文）。
 * tip 里已有 from 且轨上已有同游标的条目跳过；不裁轨、不按文案并泡。
 */
export function mergeLiveBotTip(
  rail: readonly BotTimelineEntry[],
  tip: readonly BotTimelineEntry[],
  live: boolean,
): BotTimelineEntry[] {
  const history = rail.map((entry) => ({ ...entry, live: false }))
  if (!tip.length) return withLiveTipTail(history, live)

  const seenFrom = new Set(
    history.map((entry) => String(entry.from || '').trim()).filter(Boolean),
  )
  const stamped: BotTimelineEntry[] = []
  for (const entry of tip) {
    const from = String(entry.from || '').trim()
    if (from && seenFrom.has(from)) continue
    stamped.push({
      ...entry,
      id: entry.id || `live-${entry.kind}-${history.length + stamped.length}`,
      live: false,
    })
  }
  return withLiveTipTail([...history, ...stamped], live)
}

/** 去掉 live/pending，供静默同步收口。 */
export function finalizeBotRailEntries(
  entries: readonly BotTimelineEntry[],
): BotTimelineEntry[] {
  return entries.map((entry, index) => ({
    ...entry,
    id: entry.id || `${entry.kind}-${index}`,
    live: false,
    pending: false,
  }))
}

/**
 * 静默同步：用最新一页服务端摘要替换重叠尾段，保留上翻进来的更早气泡。
 * 无重叠（本轮 tip 尚无 from）时丢掉无游标尾泡，接上服务端页。
 */
export function mergeSilentRailPage(
  prev: readonly BotTimelineEntry[],
  fresh: readonly BotTimelineEntry[],
): BotTimelineEntry[] {
  if (!fresh.length) return finalizeBotRailEntries(prev)
  if (!prev.length) return [...fresh]
  const oldestFreshFrom = String(fresh[0]?.from || '').trim()
  if (oldestFreshFrom) {
    const cut = prev.findIndex((entry) => String(entry.from || '').trim() === oldestFreshFrom)
    if (cut >= 0) return [...prev.slice(0, cut), ...fresh]
  }
  const freshFroms = new Set(
    fresh.map((entry) => String(entry.from || '').trim()).filter(Boolean),
  )
  const kept = prev.filter((entry) => {
    const from = String(entry.from || '').trim()
    if (!from) return false
    return !freshFroms.has(from)
  })
  return [...kept, ...fresh]
}

/** 详情游标：若 before 空，用展示列表里下一条带 from 的气泡夹住，避免吞掉后面的用户开口。 */
export function detailBeforeCursor(
  entries: readonly BotTimelineEntry[],
  openId: string,
): string {
  const index = entries.findIndex((entry) => entry.id === openId)
  if (index < 0) return ''
  const opened = entries[index]
  const own = String(opened.before || '').trim()
  if (own) return own
  for (let i = index + 1; i < entries.length; i++) {
    const from = String(entries[i].from || '').trim()
    if (from) return from
  }
  return ''
}

export type BotRailItem =
  | { kind: 'round'; entry: BotTimelineEntry }
  | { kind: 'task'; task: BotTask }

function timeMs(raw: string): number {
  const t = Date.parse(String(raw || '').trim())
  return Number.isFinite(t) ? t : Number.POSITIVE_INFINITY
}

function itemTime(item: BotRailItem): number {
  if (item.kind === 'task') return timeMs(item.task.createdAt || '')
  const at = timeMs(item.entry.at)
  if (Number.isFinite(at)) return at
  // 页首残段 bot 往往没有可靠 at，放在已加载段最前。
  if (item.entry.kind === 'bot' && !String(item.entry.lead || '').trim()) {
    return Number.NEGATIVE_INFINITY
  }
  return Number.POSITIVE_INFINITY
}

function itemKey(item: BotRailItem): string {
  return item.kind === 'round' ? item.entry.id : item.task.sessionId
}

/** 已加载气泡最早 at；更早的长任务不插入。 */
export function loadedRoundTimeFloor(entries: readonly BotTimelineEntry[]): number | null {
  let min = Number.POSITIVE_INFINITY
  for (const entry of entries) {
    const t = timeMs(entry.at)
    if (!Number.isFinite(t)) continue
    if (t < min) min = t
  }
  return Number.isFinite(min) ? min : null
}

/** 气泡与长任务按创建时间排成一条时间线；早于已加载段的长任务不插入。 */
export function mergeBotRailByTime(
  entries: BotTimelineEntry[],
  tasks: readonly BotTask[],
): BotRailItem[] {
  const floor = loadedRoundTimeFloor(entries)
  const visibleTasks =
    floor == null
      ? [...tasks]
      : tasks.filter((task) => {
          const t = timeMs(task.createdAt || '')
          return Number.isFinite(t) && t >= floor
        })
  const rail: BotRailItem[] = [
    ...entries.map((entry) => ({ kind: 'round' as const, entry })),
    ...visibleTasks.map((task) => ({ kind: 'task' as const, task })),
  ]
  rail.sort((a, b) => {
    const da = itemTime(a)
    const db = itemTime(b)
    if (da !== db) return da - db
    if (a.kind !== b.kind) return a.kind === 'round' ? -1 : 1
    return itemKey(a).localeCompare(itemKey(b))
  })
  return rail
}
