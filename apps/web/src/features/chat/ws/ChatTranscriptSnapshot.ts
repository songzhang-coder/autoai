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
import {
  formatToolDetailPre,
  formatToolResultContent,
  toolResultImages,
  toolRowLineSummary,
  toolStatusText,
} from './ChatTranscriptToolFormat'

export { formatToolDurationMs } from './ChatTranscriptToolFormat'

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
