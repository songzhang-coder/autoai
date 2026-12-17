/**
 * Chat transcript 工具配对与 run 单元快照。
 * 将时间线事件归一为可序列化的 message/tool 单元；回合态与工具进度读自所属会话。
 */

import { beatLabel } from '../beatLabel'
import type {
  ChatTimelineMessage,
  ChatTimelineTool,
  ChatTimelineUnit,
} from '../timelineTypes'
import { type KnownPathIndex } from '../chatFileLink'
import { renderTranscriptMarkdown, renderTranscriptMessageMarkup } from './ChatTranscriptMarkup'
import {
  buildToolPairMap,
  contentToPlainText,
  extractMessageBody,
  extractSystemMessageText,
  formatChannelInboundLabel,
  getMessageContentBlocks,
  getRawUserMessageText,
  shouldShowWsAssistantBody,
  shouldShowWsUserMessage,
  toolInputSummary,
  unwrapChannelWrappedText,
  type ContentBlock,
  type ToolPairMap,
} from './ChatTranscriptParse'
import type {
  TranscriptRunMessage,
  TranscriptSourceAgentMessage,
  TranscriptStreamSlot,
  TranscriptTimelineEvent,
} from './ChatTranscriptStore'
import { buildOperatedPathIndex } from './operatedFilePaths'

/** 工具实时进度条目。 */
export type ToolProgressEntry = {
  toolName?: string
  elapsedTimeSeconds?: number
  totalLines?: number
  outputTail?: string
}

/** 所属会话提供的回合态与工具进度。 */
export type ChatTranscriptSnapshotRuntime = {
  isSessionTurnActive: () => boolean
  getToolProgress: (toolUseId: string) => ToolProgressEntry | null | undefined
  clearToolProgress: (toolUseId: string) => void
}

/** snapshotRunUnits 选项：详情弹窗展开工具行并用完整 pre。 */
type SnapshotRunUnitsOpts = {
  sessionId?: string
  detailView?: boolean
  /** 模型操作过的文件路径索引；缺省则从 messagesByRun 现算 */
  knownPaths?: KnownPathIndex
  /** 该 run 正在直播的助手正文（按 buffer index 覆盖展示）。 */
  liveStream?: TranscriptStreamSlot | null
}

/** normalize 中间单元：工具行。 */
type NormalizedToolUnit = {
  kind: 'tool'
  ev: TranscriptTimelineEvent
  isScheduled?: boolean
  toolUseId: string
  callBlock: ContentBlock | null
  resultBlock: ContentBlock | null
}

/** normalize 中间单元：普通消息。 */
type NormalizedMessageUnit = {
  kind: 'message'
  ev: TranscriptTimelineEvent
  m: unknown
  messageType: 'user' | 'assistant' | 'system' | 'thinking'
  contentBlocks?: ContentBlock[]
}

/** normalize 中间单元：Agent source。 */
type NormalizedSourceUnit = {
  kind: 'source'
  ev: TranscriptTimelineEvent
  isScheduled?: boolean
}

type NormalizedUnit = NormalizedToolUnit | NormalizedMessageUnit | NormalizedSourceUnit

/** 工具状态展示文案。 */
type ToolStatusText = {
  label: string
  className: string
  outputTail?: string
  /** 进行中且有落库 startedAt 时带回，供行内秒级刷新 */
  startedAt?: string
}

/** 读 tool_result.durationMs；缺省或非法返回 null（旧数据不拼时长）。 */
function readToolDurationMs(block: ContentBlock | null | undefined): number | null {
  if (!block) return null
  const raw = block.durationMs as unknown
  if (typeof raw === 'number' && Number.isFinite(raw)) return Math.max(0, Math.floor(raw))
  if (typeof raw === 'string' && raw.trim() !== '') {
    const n = Number(raw)
    if (Number.isFinite(n)) return Math.max(0, Math.floor(n))
  }
  return null
}

/** 单次工具耗时短格式：`1.2s` / `12s` / `1:05`。 */
export function formatToolDurationMs(ms: number): string {
  const clamped = Math.max(0, Math.floor(Number(ms) || 0))
  if (clamped < 60_000) {
    const tenths = Math.round(clamped / 100) / 10
    if (Number.isInteger(tenths)) return `${tenths}s`
    return `${tenths.toFixed(1)}s`
  }
  const totalSec = Math.floor(clamped / 1000)
  const m = Math.floor(totalSec / 60)
  const s = totalSec % 60
  return `${m}:${s < 10 ? '0' + s : String(s)}`
}

function toolDurationSuffix(ms: number | null): string {
  if (ms == null) return ''
  return ' · ' + formatToolDurationMs(ms)
}

/**
 * 根据是否已有 tool_result、落库 startedAt、以及实时 tool.progress 返回展示用状态文案。
 * turn 已结束后仍无 result 的视为收尾孤儿，不再标「进行中」。
 */
function toolStatusText(
  resultBlock: ContentBlock | null | undefined,
  callBlock: ContentBlock | null | undefined,
  toolUseId: string,
  runtime: ChatTranscriptSnapshotRuntime,
): ToolStatusText {
  if (resultBlock) {
    const dur = toolDurationSuffix(readToolDurationMs(resultBlock))
    if (resultBlock.is_error === true) return { label: '失败' + dur, className: 'is-err' }
    return { label: '成功' + dur, className: 'is-ok' }
  }
  if (!runtime.isSessionTurnActive()) {
    return { label: '已结束', className: 'is-ended' }
  }
  const progress = toolUseId ? runtime.getToolProgress(toolUseId) : null
  const hasTail = !!(progress?.outputTail && String(progress.outputTail).trim())
  const quietSuffix = progress && !hasTail ? ' · 暂无新输出' : ''
  const startedAt =
    typeof callBlock?.startedAt === 'string' ? callBlock.startedAt.trim() : ''
  const startMs = startedAt ? Date.parse(startedAt) : NaN
  if (Number.isFinite(startMs)) {
    const sec = Math.max(0, Math.floor((Date.now() - startMs) / 1000))
    return {
      label: '进行中 · 已跑 ' + sec + 's' + quietSuffix,
      className: 'is-running',
      outputTail: progress?.outputTail || '',
      startedAt,
    }
  }
  if (progress && Number.isFinite(progress.elapsedTimeSeconds)) {
    const sec = Math.max(0, Math.floor(progress.elapsedTimeSeconds as number))
    return {
      label: '进行中 · 已跑 ' + sec + 's' + quietSuffix,
      className: 'is-running',
      outputTail: progress.outputTail || '',
    }
  }
  return { label: '进行中', className: 'is-running' }
}

/**
 * 将时间线事件转为 message / tool / source 渲染单元；已并入工具行的纯 tool_result 用户消息不再单独输出。
 * pairMapOverride：跨时间线段的全局配对（同 run 全量 buffer），避免 call/result 分部落在不同段时误标进行中。
 * renderedToolIdsOverride：同 run 跨段去重，避免同一 tool_use_id 画两次。
 */
function normalizeRunItemsForDisplay(
  items: TranscriptTimelineEvent[],
  pairMapOverride: ToolPairMap | null | undefined,
  renderedToolIdsOverride: Set<string> | null | undefined,
): NormalizedUnit[] {
  const pairMap =
    pairMapOverride instanceof Map ? pairMapOverride : buildToolPairMap(items)
  const renderedToolIds =
    renderedToolIdsOverride instanceof Set ? renderedToolIdsOverride : new Set<string>()
  const units: NormalizedUnit[] = []

  for (let i = 0; i < items.length; i++) {
    const ev = items[i]
    if (ev.kind === 'source') {
      units.push({ kind: 'source', ev: ev })
      continue
    }

    const item = ev.payload as TranscriptRunMessage | null
    const m = (item && item.message ? item.message : null) as {
      type?: string
      content?: unknown
      subtype?: string
    } | null
    if (!m) continue

    if (m.type === 'user') {
      if (!shouldShowWsUserMessage(m)) continue
      const blocks = getMessageContentBlocks(m)
      const toolResultBlocks = blocks.filter((b) => b && b.type === 'tool_result')
      const nonToolBlocks = blocks.filter((b) => b && b.type !== 'tool_result')

      for (let j = 0; j < toolResultBlocks.length; j++) {
        const tr = toolResultBlocks[j]
        const tid = tr.tool_use_id
        if (!tid || renderedToolIds.has(tid)) continue
        const pair = pairMap.get(tid)
        units.push({
          kind: 'tool',
          ev: ev,
          isScheduled: ev.scheduledTrigger === true,
          toolUseId: tid,
          callBlock: pair && pair.callBlock ? pair.callBlock : null,
          resultBlock: tr,
        })
        renderedToolIds.add(tid)
      }

      if (nonToolBlocks.length > 0) {
        const rawBody = contentToPlainText(nonToolBlocks).trim()
        const unwrapped = unwrapChannelWrappedText(rawBody)
        if (unwrapped.body.trim() || ev.scheduledTrigger === true) {
          units.push({
            kind: 'message',
            ev: ev,
            m: m,
            messageType: 'user',
            contentBlocks: nonToolBlocks,
          })
        }
      }
      continue
    }

    if (m.type === 'assistant') {
      const blocks = getMessageContentBlocks(m)
      const thinkingBlocks = blocks.filter((b) => b && b.type === 'thinking')
      const textBlocks = blocks.filter(
        (b) => b && b.type !== 'tool_use' && b.type !== 'thinking',
      )
      const toolBlocks = blocks.filter((b) => b && b.type === 'tool_use')

      for (let j = 0; j < thinkingBlocks.length; j++) {
        const th = thinkingBlocks[j]
        const thinkingText =
          typeof th.thinking === 'string' ? th.thinking.trim() : ''
        if (!thinkingText) continue
        units.push({
          kind: 'message',
          ev: ev,
          m: m,
          messageType: 'thinking',
          contentBlocks: [th],
        })
      }

      if (textBlocks.length > 0) {
        const body = contentToPlainText(textBlocks).trim()
        if (body) {
          units.push({
            kind: 'message',
            ev: ev,
            m: m,
            messageType: 'assistant',
            contentBlocks: textBlocks,
          })
        }
      }

      for (let j = 0; j < toolBlocks.length; j++) {
        const tu = toolBlocks[j]
        const tid = tu.id
        if (!tid || renderedToolIds.has(tid)) continue
        const pair = pairMap.get(tid)
        units.push({
          kind: 'tool',
          ev: ev,
          isScheduled: ev.scheduledTrigger === true,
          toolUseId: tid,
          callBlock: tu,
          resultBlock: pair && pair.resultBlock ? pair.resultBlock : null,
        })
        renderedToolIds.add(tid)
      }
      continue
    }

    if (m.type === 'system') {
      units.push({
        kind: 'message',
        ev: ev,
        m: m,
        messageType: 'system',
      })
    }
  }
  return units
}

/** 工具行单行摘要：优先后端 title，否则从入参兜底。 */
function toolRowLineSummary(callBlock: ContentBlock | null | undefined): string {
  if (!callBlock) return ''
  if (typeof callBlock.title === 'string' && callBlock.title.trim()) {
    return callBlock.title.trim()
  }
  if (callBlock.input !== undefined) {
    return toolInputSummary(callBlock.input)
  }
  return ''
}

/** 将工具入参 / 结果格式化为 pre 可读文本。 */
function formatToolDetailPre(value: unknown): string {
  if (typeof value === 'string') return value
  try {
    return JSON.stringify(value, null, 2)
  } catch {
    return String(value)
  }
}

/**
 * 将 tool_result.content 展平为可读正文。
 * content 常为 text 块数组，主时间线与详情均直接展示正文，避免多包一层 JSON。
 * 若 content 本身是 JSON 数组字符串，先解析再展平。
 */
function formatToolResultContent(content: unknown, _fullDetail?: boolean): string {
  let value: unknown = content
  if (typeof value === 'string') {
    const raw = value
    const trimmed = raw.trim()
    if (trimmed.startsWith('[')) {
      try {
        value = JSON.parse(trimmed)
      } catch {
        return raw
      }
    } else {
      return raw
    }
  }
  if (Array.isArray(value)) {
    const plain = contentToPlainText(value).trim()
    if (plain) return plain
  }
  return formatToolDetailPre(value)
}

function toolResultImages(
  block: ContentBlock | null | undefined,
): Array<{ mime: string; dataUrl: string }> | undefined {
  const raw = block && Array.isArray(block.images) ? block.images : []
  const out: Array<{ mime: string; dataUrl: string }> = []
  for (const item of raw) {
    const b64 = String(item?.base64 || '').trim()
    if (!b64) continue
    const mime = String(item?.mime || 'image/jpeg').trim() || 'image/jpeg'
    out.push({ mime, dataUrl: 'data:' + mime + ';base64,' + b64 })
  }
  return out.length ? out : undefined
}

/**
 * 将 run 内事件快照为可序列化 timeline 单元（工具行 + 消息）。
 * 配对优先用同 run 全量 buffer，避免跨段 call/result 错配。
 * 会话主时间线会把相邻工具收成可展开组；详情弹窗不折叠。
 */
export function snapshotRunUnits(
  items: TranscriptTimelineEvent[],
  runId: string,
  defaultSourceAgent: string,
  renderedToolIds: Set<string> | null,
  opts: SnapshotRunUnitsOpts | undefined,
  messagesByRun: Map<string, Array<TranscriptRunMessage | null>>,
  runtime: ChatTranscriptSnapshotRuntime,
): ChatTimelineUnit[] {
  const detailView = !!(opts && opts.detailView)
  const knownPaths = opts?.knownPaths || buildOperatedPathIndex([])
  const liveStream = opts?.liveStream ?? null
  const runBuffer = messagesByRun.get(runId)
  const pairMap = buildToolPairMap(Array.isArray(runBuffer) ? runBuffer : items)
  const units = normalizeRunItemsForDisplay(items, pairMap, renderedToolIds)
  const out: ChatTimelineUnit[] = []

  for (let u = 0; u < units.length; u++) {
    const unit = units[u]
    const ev = unit.ev
    const messageAgent = (ev && ev.sourceAgent) || defaultSourceAgent
    const scheduled =
      ('isScheduled' in unit && unit.isScheduled === true) ||
      (ev && ev.scheduledTrigger === true)

    if (unit.kind === 'tool') {
      const callBlock = unit.callBlock
      const resultBlock = unit.resultBlock
      const toolUseId =
        (typeof unit.toolUseId === 'string' && unit.toolUseId) ||
        (callBlock && callBlock.id) ||
        (resultBlock && resultBlock.tool_use_id) ||
        ''
      const status = toolStatusText(resultBlock, callBlock, toolUseId, runtime)
      const resultText = resultBlock
        ? formatToolResultContent(resultBlock.content, detailView)
        : ''
      const runMsg = ev.payload as TranscriptRunMessage
      const toolName = (callBlock && callBlock.name) || 'tool'
      const hasCallInput = !!(callBlock && callBlock.input !== undefined)
      // 摘要页即使有标题短入参，展开仍拉 full（结果/完整入参）。
      const historySummary = runMsg.historySummary === true
      // 列表标题以后端 tool_use.title 为准（reason || 入参）；缺省再兜底。
      const serverTitle =
        typeof callBlock?.title === 'string' ? callBlock.title.trim() : ''
      const listTitle = serverTitle || toolRowLineSummary(callBlock) || toolName
      const toolUnit: ChatTimelineTool = {
        kind: 'tool',
        toolUseId: toolUseId,
        name: toolName,
        listTitle,
        summary: listTitle,
        statusLabel: status.label,
        statusClass: status.className,
        startedAt: status.startedAt,
        input: hasCallInput ? formatToolDetailPre(callBlock!.input) : '',
        liveOutput: !resultBlock && status.outputTail ? status.outputTail : '',
        result: resultText,
        scheduled: scheduled,
        // 与会话窗口一致：默认折叠；详情弹窗仅放开 pre 高度上限
        defaultOpen: false,
        fullPre: detailView,
        images: toolResultImages(resultBlock),
        historySummary: historySummary || undefined,
        historyCursor: historySummary ? runMsg.cursor || undefined : undefined,
        sessionId: historySummary ? opts?.sessionId || undefined : undefined,
      }
      out.push(toolUnit)
      if (resultBlock && toolUseId) runtime.clearToolProgress(toolUseId)
      continue
    }

    if (unit.kind === 'source') {
      const msg = ev.payload as TranscriptSourceAgentMessage | null
      if (!msg || !msg.text) continue
      const corrText = msg.correlationId ? ' corr=' + msg.correlationId : ''
      const sourceUnit: ChatTimelineMessage = {
        kind: 'message',
        type: msg.status === 'failed' ? 'system' : 'source',
        label:
          'sourceAgent: ' +
          (msg.source || messageAgent) +
          ' run=' +
          runId +
          corrText,
        text: msg.text,
        html: renderTranscriptMarkdown(msg.text, knownPaths),
        renderAsMarkdown: true,
        scheduled: scheduled,
        pending: false,
        channelInbound: false,
        at: ev.ts,
      }
      out.push(sourceUnit)
      continue
    }

    const m = unit.m as {
      type?: string
      content?: unknown
      subtype?: string
    } | null
    if (!m) continue

    if (unit.messageType === 'user') {
      const rawUserText = getRawUserMessageText(m, unit.contentBlocks)
      const unwrapped = unwrapChannelWrappedText(rawUserText)
      const body = unwrapped.body.trim()
      const channelLabel = formatChannelInboundLabel(unwrapped.meta)
      if (scheduled) {
        const runMsg = ev.payload as TranscriptRunMessage
        out.push({
          kind: 'message',
          type: 'beat',
          label: beatLabel(runMsg?.beat),
          text: body,
          html: '',
          renderAsMarkdown: false,
          scheduled: true,
          pending: false,
          channelInbound: false,
          at: ev.ts,
        })
        continue
      }
      if (!body) continue
      out.push({
        kind: 'message',
        type: 'user',
        label: channelLabel
          ? 'Channel · ' + channelLabel
          : 'User · agent=' + messageAgent,
        text: body,
        html: renderTranscriptMessageMarkup(body),
        renderAsMarkdown: false,
        scheduled: false,
        pending: false,
        channelInbound: !!channelLabel,
        at: ev.ts,
      })
      continue
    }

    if (unit.messageType === 'thinking') {
      const blocks = unit.contentBlocks || []
      const parts: string[] = []
      for (let j = 0; j < blocks.length; j++) {
        const th = blocks[j]
        if (th && typeof th.thinking === 'string' && th.thinking.trim()) {
          parts.push(th.thinking.trim())
        }
      }
      const body = parts.join('\n\n')
      if (!body) continue
      out.push({
        kind: 'message',
        type: 'thinking',
        label: body.length < 80 ? '思考片刻' : '思考',
        text: body,
        html: '',
        renderAsMarkdown: false,
        scheduled: scheduled,
        pending: false,
        channelInbound: false,
        at: ev.ts,
      })
      continue
    }

    if (unit.messageType === 'assistant') {
      const bufferIndex =
        typeof ev.bufferIndex === 'number' && ev.bufferIndex >= 0 ? ev.bufferIndex : -1
      const streamText =
        liveStream && liveStream.index === bufferIndex ? liveStream.text : ''
      const body = streamText.trim()
        ? streamText.trim()
        : unit.contentBlocks
          ? contentToPlainText(unit.contentBlocks).trim()
          : extractMessageBody(m).trim()
      if (!streamText && !shouldShowWsAssistantBody(body)) continue
      out.push({
        kind: 'message',
        type: 'assistant',
        label: '',
        text: body,
        html: renderTranscriptMarkdown(body, knownPaths),
        renderAsMarkdown: true,
        scheduled: scheduled,
        pending: false,
        channelInbound: false,
        at: ev.ts,
      })
      continue
    }

    if (unit.messageType === 'system') {
      let raw = extractSystemMessageText(m)
      if (!raw.trim() && detailView) {
        raw = JSON.stringify(m, null, 2)
      }
      if (!raw.trim()) continue
      out.push({
        kind: 'message',
        type: 'system',
        label: 'System · agent=' + messageAgent,
        text: raw,
        html: renderTranscriptMessageMarkup(raw),
        renderAsMarkdown: false,
        scheduled: scheduled,
        pending: false,
        channelInbound: false,
        at: ev.ts,
      })
    }
  }
  return out
}
