import type {
  ChatTimelineMessage,
  ChatTimelineSnapshot,
  ChatTimelineTool,
  ChatTimelineUnit,
} from '@/features/chat/timelineTypes'
import type { BotTask } from '../botListApi'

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
