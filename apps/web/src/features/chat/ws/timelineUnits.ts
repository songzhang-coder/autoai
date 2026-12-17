/**
 * 后端聚合的 timeline units：解析、补 markdown、live 薄追加。
 */
import type {
  ChatTimelineMessage,
  ChatTimelineTool,
  ChatTimelineToolGroup,
  ChatTimelineUnit,
} from '../timelineTypes'
import { renderTranscriptMarkdown } from './ChatTranscriptMarkup'
import { formatToolDurationMs } from './ChatTranscriptSnapshot'

function isRecord(v: unknown): v is Record<string, unknown> {
  return !!v && typeof v === 'object'
}

function str(v: unknown): string {
  return typeof v === 'string' ? v.trim() : ''
}

/** 把 API units[] 收成类型化单元，并补助手 markdown html。 */
export function parseTimelineUnits(raw: unknown): ChatTimelineUnit[] {
  if (!Array.isArray(raw)) return []
  const out: ChatTimelineUnit[] = []
  for (const row of raw) {
    const u = parseOneUnit(row)
    if (u) out.push(u)
  }
  return out
}

function parseOneUnit(raw: unknown): ChatTimelineUnit | null {
  if (!isRecord(raw)) return null
  const kind = str(raw.kind)
  if (kind === 'toolGroup') {
    const last = parseTool(raw.last)
    if (!last) return null
    const hiddenRaw = Array.isArray(raw.hidden) ? raw.hidden : []
    const hidden: ChatTimelineTool[] = []
    for (const h of hiddenRaw) {
      const t = parseTool(h)
      if (t) hidden.push(t)
    }
    const group: ChatTimelineToolGroup = { kind: 'toolGroup', hidden, last }
    return group
  }
  if (kind === 'tool') return parseTool(raw)
  if (kind === 'message') return parseMessage(raw)
  return null
}

function parseTool(raw: unknown): ChatTimelineTool | null {
  if (!isRecord(raw) || str(raw.kind) !== 'tool') return null
  const tool: ChatTimelineTool = {
    kind: 'tool',
    toolUseId: str(raw.toolUseId),
    name: str(raw.name) || 'tool',
    listTitle: str(raw.listTitle) || str(raw.summary) || str(raw.name) || 'tool',
    summary: str(raw.summary) || str(raw.listTitle) || str(raw.name) || 'tool',
    statusLabel: str(raw.statusLabel) || '已结束',
    statusClass: str(raw.statusClass) || 'is-ended',
    input: typeof raw.input === 'string' ? raw.input : '',
    liveOutput: typeof raw.liveOutput === 'string' ? raw.liveOutput : '',
    result: typeof raw.result === 'string' ? raw.result : '',
    scheduled: raw.scheduled === true,
    defaultOpen: raw.defaultOpen === true,
    historySummary: raw.historySummary === true || undefined,
    historyCursor: str(raw.historyCursor) || undefined,
    sessionId: str(raw.sessionId) || undefined,
    startedAt: str(raw.startedAt) || undefined,
  }
  return tool
}

function parseMessage(raw: unknown): ChatTimelineMessage | null {
  if (!isRecord(raw) || str(raw.kind) !== 'message') return null
  const type = str(raw.type) as ChatTimelineMessage['type']
  const allowed = new Set([
    'user',
    'assistant',
    'system',
    'source',
    'thinking',
    'beat',
  ])
  if (!allowed.has(type)) return null
  const text = typeof raw.text === 'string' ? raw.text : ''
  let html = typeof raw.html === 'string' ? raw.html : ''
  const renderAsMarkdown = raw.renderAsMarkdown === true
  if (renderAsMarkdown && !html && text) {
    html = renderTranscriptMarkdown(text)
  }
  return {
    kind: 'message',
    type,
    label: str(raw.label),
    text,
    html,
    renderAsMarkdown,
    scheduled: raw.scheduled === true,
    pending: raw.pending === true,
    channelInbound: raw.channelInbound === true,
    at: str(raw.at) || undefined,
  }
}

function contentBlocks(message: unknown): Record<string, unknown>[] {
  const root = isRecord(message) ? message : null
  if (!root) return []
  const inner = isRecord(root.message) ? root.message : root
  const content = inner.content
  if (!Array.isArray(content)) return []
  return content.filter(isRecord) as Record<string, unknown>[]
}

function blocksPlain(blocks: Record<string, unknown>[]): string {
  const parts: string[] = []
  for (const b of blocks) {
    const t = str(b.type)
    if (t === 'text' || t === '') {
      const text = typeof b.text === 'string' ? b.text.trim() : ''
      if (text) parts.push(text)
    }
  }
  return parts.join('\n').trim()
}

function toolStatusFromResult(result: Record<string, unknown> | null): {
  label: string
  className: string
} {
  if (!result) return { label: '进行中', className: 'is-running' }
  const raw = result.durationMs
  let dur = ''
  if (typeof raw === 'number' && Number.isFinite(raw)) {
    dur = ' · ' + formatToolDurationMs(raw)
  }
  if (result.is_error === true) return { label: '失败' + dur, className: 'is-err' }
  return { label: '成功' + dur, className: 'is-ok' }
}

function mapToolsInUnits(
  units: ChatTimelineUnit[],
  patchOne: (tool: ChatTimelineTool) => ChatTimelineTool,
): ChatTimelineUnit[] {
  return units.map((u) => {
    if (u.kind === 'tool') return patchOne(u)
    if (u.kind === 'toolGroup') {
      return {
        ...u,
        hidden: u.hidden.map(patchOne),
        last: patchOne(u.last),
      }
    }
    return u
  })
}

function updateToolInUnits(
  units: ChatTimelineUnit[],
  toolUseId: string,
  patch: Partial<ChatTimelineTool>,
): ChatTimelineUnit[] {
  return mapToolsInUnits(units, (tool) =>
    tool.toolUseId === toolUseId ? { ...tool, ...patch } : tool,
  )
}

/** 同 toolUseId 已存在则改写，否则追加（避免 started/completed 或重放叠两条）。 */
function appendToolUnit(units: ChatTimelineUnit[], tool: ChatTimelineTool): ChatTimelineUnit[] {
  const id = tool.toolUseId
  if (id) {
    let found = false
    const next = mapToolsInUnits(units, (existing) => {
      if (existing.toolUseId !== id) return existing
      found = true
      return { ...existing, ...tool }
    })
    if (found) return next
  }
  return [...units, tool]
}

function formatDetailPre(value: unknown): string {
  if (value == null) return ''
  if (typeof value === 'string') return value
  try {
    return JSON.stringify(value, null, 2)
  } catch {
    return String(value)
  }
}

function formatResultContent(content: unknown): string {
  if (content == null) return ''
  if (typeof content === 'string') return content
  if (Array.isArray(content)) {
    const parts: string[] = []
    for (const row of content) {
      if (!isRecord(row)) continue
      if (typeof row.text === 'string' && row.text.trim()) parts.push(row.text)
    }
    if (parts.length) return parts.join('\n')
  }
  return formatDetailPre(content)
}

/**
 * 展开 full 详情后：把同 toolUseId 的入参/结果写回 units，清掉 historySummary。
 */
export function patchUnitsFromFullMessages(
  units: ChatTimelineUnit[],
  messages: unknown[],
): ChatTimelineUnit[] {
  const calls = new Map<string, Record<string, unknown>>()
  const results = new Map<string, Record<string, unknown>>()
  for (const item of messages) {
    if (!isRecord(item)) continue
    for (const b of contentBlocks(item.message ?? item)) {
      const t = str(b.type)
      if (t === 'tool_use') {
        const id = str(b.id)
        if (id) calls.set(id, b)
      } else if (t === 'tool_result') {
        const id = str(b.tool_use_id)
        if (id) results.set(id, b)
      }
    }
  }
  if (!calls.size && !results.size) return units
  return mapToolsInUnits(units, (tool) => {
    const id = tool.toolUseId
    if (!id || (!calls.has(id) && !results.has(id))) return tool
    const call = calls.get(id)
    const result = results.get(id)
    const status = toolStatusFromResult(result ?? null)
    return {
      ...tool,
      input:
        call && call.input !== undefined
          ? formatDetailPre(call.input)
          : tool.input,
      result: result ? formatResultContent(result.content) : tool.result,
      statusLabel: result ? status.label : tool.statusLabel,
      statusClass: result ? status.className : tool.statusClass,
      historySummary: undefined,
      historyCursor: undefined,
      liveOutput: '',
      startedAt: undefined,
    }
  })
}

/**
 * 把一条 live message（item.completed 的 message）薄追加进 units。
 * 不做整页重聚合。
 */
export function appendLiveMessageToUnits(
  units: ChatTimelineUnit[],
  message: unknown,
  opts?: { sessionId?: string },
): ChatTimelineUnit[] {
  const root = isRecord(message) ? message : null
  if (!root) return units
  const msgType = str(root.type)
  const blocks = contentBlocks(root)
  let next = units

  if (msgType === 'assistant') {
    for (const b of blocks) {
      if (str(b.type) !== 'thinking') continue
      const text =
        (typeof b.thinking === 'string' ? b.thinking.trim() : '') ||
        (typeof b.text === 'string' ? b.text.trim() : '')
      if (!text) continue
      next = [
        ...next,
        {
          kind: 'message',
          type: 'thinking',
          label: 'Thinking',
          text,
          html: '',
          renderAsMarkdown: false,
          scheduled: false,
          pending: false,
          channelInbound: false,
        },
      ]
    }
    const textBlocks = blocks.filter(
      (b) => str(b.type) !== 'tool_use' && str(b.type) !== 'thinking',
    )
    const text = blocksPlain(textBlocks)
    if (text) {
      next = [
        ...next,
        {
          kind: 'message',
          type: 'assistant',
          label: 'Assistant',
          text,
          html: renderTranscriptMarkdown(text),
          renderAsMarkdown: true,
          scheduled: false,
          pending: false,
          channelInbound: false,
        },
      ]
    }
    for (const b of blocks) {
      if (str(b.type) !== 'tool_use') continue
      const id = str(b.id)
      if (!id) continue
      const name = str(b.name) || 'tool'
      const listTitle = str(b.title) || name
      const tool: ChatTimelineTool = {
        kind: 'tool',
        toolUseId: id,
        name,
        listTitle,
        summary: listTitle,
        statusLabel: '进行中',
        statusClass: 'is-running',
        startedAt: str(b.startedAt) || undefined,
        // live 全文已在 WS 里：写入入参，展开不依赖 historySummary hydrate。
        input: b.input !== undefined ? formatDetailPre(b.input) : '',
        liveOutput: '',
        result: '',
        scheduled: false,
        sessionId: opts?.sessionId,
      }
      next = appendToolUnit(next, tool)
    }
    return next
  }

  if (msgType === 'user') {
    for (const b of blocks) {
      if (str(b.type) !== 'tool_result') continue
      const id = str(b.tool_use_id)
      if (!id) continue
      const status = toolStatusFromResult(b)
      next = updateToolInUnits(next, id, {
        statusLabel: status.label,
        statusClass: status.className,
        startedAt: undefined,
        liveOutput: '',
        result: formatResultContent(b.content),
      })
    }
    const nonTool = blocks.filter((b) => str(b.type) !== 'tool_result')
    const text = blocksPlain(nonTool)
    if (text) {
      next = [
        ...next,
        {
          kind: 'message',
          type: 'user',
          label: 'User',
          text,
          html: '',
          renderAsMarkdown: false,
          scheduled: false,
          pending: false,
          channelInbound: false,
        },
      ]
    }
  }
  return next
}
