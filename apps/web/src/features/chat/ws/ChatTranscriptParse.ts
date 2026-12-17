/**
 * Chat transcript 纯解析。
 * 只做消息正文 / run 预览的文本解析，不依赖 marked / DOM / 运行时状态。
 * React store 与遗留副作用共用同一实现，避免双份解析逻辑漂移。
 */

import type {
  TranscriptRunMessage,
  TranscriptSourceAgentMessage,
  TranscriptTimelineEvent,
} from './ChatTranscriptStore'

/** content 块的宽松形状；仅覆盖解析用到的字段。 */
export type ContentBlock = {
  type?: string
  text?: string
  thinking?: string
  name?: string
  /** 后端下发的列表标题（reason || 入参一行） */
  title?: string
  input?: unknown
  content?: unknown
  id?: string
  tool_use_id?: string
  is_error?: boolean
  images?: Array<{ mime?: string; base64?: string }>
  /** tool_use 开始时刻（RFC3339），进行中按此前端计时 */
  startedAt?: string
  /** tool_result 完成后写入的墙钟毫秒 */
  durationMs?: number
}

/** WS 下行 message 的宽松形状。 */
type ChatMessage = {
  type?: string
  subtype?: string
  isMeta?: boolean
  content?: unknown
  message?: { content?: unknown } | null
  error?: unknown
}

/** channel 入站包裹的元信息。 */
type ChannelMeta = Record<string, string>

/** tool_use ↔ tool_result 的配对条目。 */
export type ToolPairEntry = {
  callBlock?: ContentBlock | null
  callEv?: TranscriptTimelineEvent | null
  resultBlock?: ContentBlock | null
  resultEv?: TranscriptTimelineEvent | null
}

export type ToolPairMap = Map<string, ToolPairEntry>

/** tool 摘要单行最大展示长度。 */
const TOOL_SUMMARY_MAX_LEN = 80

/** resume 合成 assistant 占位文案，UI 不展示。 */
const WS_SYNTHETIC_ASSISTANT_TEXTS = new Set(['No response requested.'])

/** 从 message 取出 content 块数组；字符串 content 视为单段 text。 */
export function getMessageContentBlocks(m: unknown): ContentBlock[] {
  const msg = m as ChatMessage | null
  if (!msg || !msg.message || msg.message.content === undefined) return []
  const c = msg.message.content
  if (typeof c === 'string') return [{ type: 'text', text: c }]
  if (Array.isArray(c)) return c as ContentBlock[]
  return []
}

/** 将 content（字符串 / 块数组 / 任意对象）拼成可读纯文本 / Markdown 源。 */
export function contentToPlainText(content: unknown): string {
  if (content == null) return ''
  if (typeof content === 'string') return content
  if (!Array.isArray(content)) {
    try {
      return JSON.stringify(content, null, 2)
    } catch {
      return String(content)
    }
  }
  const parts: string[] = []
  for (const raw of content) {
    const block = raw as ContentBlock | null
    if (!block || typeof block !== 'object') continue
    // 兼容缺 type 的 { text } 块（部分链路会丢掉 type，只保留 text）
    if (
      (block.type === 'text' || block.type == null || block.type === '') &&
      typeof block.text === 'string'
    ) {
      parts.push(block.text)
    } else if (block.type === 'thinking') {
      const th = block.thinking
      if (typeof th === 'string' && th) parts.push('\n\n*思考*\n\n' + th)
    } else if (block.type === 'tool_use') {
      const name = block.name || 'tool'
      let inp = ''
      try {
        inp = JSON.stringify(block.input, null, 2)
      } catch {
        inp = String(block.input)
      }
      parts.push('\n\n**`' + name + '`**\n\n```json\n' + inp.slice(0, 12000) + '\n```\n')
    } else if (block.type === 'tool_result') {
      let c = block.content
      if (typeof c !== 'string') {
        try {
          c = JSON.stringify(c, null, 2)
        } catch {
          c = String(c)
        }
      }
      parts.push('\n\n```\n' + String(c).slice(0, 8000) + '\n```\n')
    }
  }
  return parts.join('')
}

/** 从 tool_use.input 提取一行摘要，优先展示用户最关心的参数字段。 */
export function toolInputSummary(input: unknown): string {
  if (!input || typeof input !== 'object') return ''
  const o = input as Record<string, unknown>
  // Shell：command 已是完整摘要，勿再拼 description/title（ACP 常二者相同）。
  // reason 优先；列表标题由 ToolRowFrame / toolListTitle 再算一遍，此处作 summary 兜底。
  if (typeof o.reason === 'string' && o.reason.trim()) {
    const reason = o.reason.replace(/\s+/g, ' ').trim()
    if (reason.length > TOOL_SUMMARY_MAX_LEN) {
      return reason.slice(0, TOOL_SUMMARY_MAX_LEN) + '…'
    }
    return reason
  }
  if (typeof o.command === 'string' && o.command.trim()) {
    const cmd = o.command.replace(/\s+/g, ' ').trim()
    if (cmd.length > TOOL_SUMMARY_MAX_LEN) {
      return cmd.slice(0, TOOL_SUMMARY_MAX_LEN) + '…'
    }
    return cmd
  }
  const parts: string[] = []
  const keys = [
    'action',
    'title',
    'nodeId',
    'pattern',
    'file_path',
    'path',
    'prompt',
    'description',
    'query',
    'url',
    'skill',
  ]
  for (let i = 0; i < keys.length; i++) {
    const v = o[keys[i]]
    if (typeof v === 'string' && v) parts.push(v)
  }
  for (const arrKey of ['args', 'files']) {
    const v = o[arrKey]
    if (Array.isArray(v) && v.every((x) => typeof x === 'string')) {
      parts.push(v.join(' '))
    }
  }
  let text = parts.join(' ').replace(/\s+/g, ' ').trim()
  if (!text) {
    try {
      text = JSON.stringify(input)
    } catch {
      text = String(input)
    }
  }
  if (text.length > TOOL_SUMMARY_MAX_LEN) {
    return text.slice(0, TOOL_SUMMARY_MAX_LEN) + '…'
  }
  return text
}

/**
 * 扫描 run 内所有事件，按 tool_use.id 与 tool_result.tool_use_id 建立配对表。
 * items 可为时间线事件（ev.payload.message）或 run buffer 行（row.message）。
 */
export function buildToolPairMap(items: unknown): ToolPairMap {
  const map: ToolPairMap = new Map()
  if (!Array.isArray(items)) return map
  for (let i = 0; i < items.length; i++) {
    const entry = items[i] as
      | (TranscriptTimelineEvent & { payload?: unknown })
      | (TranscriptRunMessage & { kind?: string })
      | null
    if (!entry || (entry as { kind?: string }).kind === 'source') continue
    const hasKind = (entry as { kind?: string }).kind !== undefined
    const row = (
      hasKind || (entry as { payload?: unknown }).payload
        ? (entry as { payload?: unknown }).payload
        : entry
    ) as { message?: unknown } | null
    const m = row && row.message ? row.message : null
    if (!m) continue
    const typed = m as ChatMessage
    const blocks = getMessageContentBlocks(m)
    if (typed.type === 'assistant') {
      for (let j = 0; j < blocks.length; j++) {
        const block = blocks[j]
        if (!block || block.type !== 'tool_use' || !block.id) continue
        const prev = map.get(block.id) || {}
        map.set(block.id, {
          callBlock: block,
          callEv: hasKind ? (entry as TranscriptTimelineEvent) : null,
          resultBlock: prev.resultBlock,
          resultEv: prev.resultEv,
        })
      }
    } else if (typed.type === 'user') {
      for (let j = 0; j < blocks.length; j++) {
        const block = blocks[j]
        if (!block || block.type !== 'tool_result' || !block.tool_use_id) continue
        const prev = map.get(block.tool_use_id) || {}
        map.set(block.tool_use_id, {
          callBlock: prev.callBlock,
          callEv: prev.callEv,
          resultBlock: block,
          resultEv: hasKind ? (entry as TranscriptTimelineEvent) : null,
        })
      }
    }
  }
  return map
}

/** 从事件中解析首个 tool_use / tool_result，供 run 预览短文案使用；摘要一律来自 tool call。 */
function extractToolPreviewFromEvent(
  ev: TranscriptTimelineEvent,
  pairMap: ToolPairMap | null,
): string {
  if (!ev || ev.kind === 'source') return ''
  const item = ev.payload as TranscriptRunMessage | null
  const m = item && item.message ? item.message : null
  if (!m) return ''
  const blocks = getMessageContentBlocks(m)
  for (let i = 0; i < blocks.length; i++) {
    const b = blocks[i]
    if (!b) continue
    if (b.type === 'tool_use') {
      const name = b.name || 'tool'
      const sum = toolInputSummary(b.input)
      return sum ? name + ' · ' + sum : name
    }
    if (b.type === 'tool_result' && b.tool_use_id) {
      const pair = pairMap && pairMap.get ? pairMap.get(b.tool_use_id) : null
      const callBlock = pair && pair.callBlock ? pair.callBlock : null
      const name = (callBlock && callBlock.name) || 'tool'
      const sum = callBlock ? toolInputSummary(callBlock.input) : ''
      return sum ? name + ' · ' + sum : name
    }
  }
  return ''
}

/**
 * 解析 channel 入站包裹：`<channel channel_type="demo" ...>正文</channel>`。
 * 页面只展示正文，channel 元信息用于标签行。
 */
export function unwrapChannelWrappedText(text: unknown): {
  body: string
  meta: ChannelMeta | null
} {
  const raw = typeof text === 'string' ? text : ''
  const matched = raw.match(/^<channel\s+([^>]+)>\s*([\s\S]*?)\s*<\/channel>\s*$/i)
  if (!matched) {
    return { body: raw, meta: null }
  }
  const attrs = matched[1] || ''
  const body = matched[2] != null ? String(matched[2]) : ''
  const meta: ChannelMeta = {}
  const attrRegex = /([a-zA-Z_][a-zA-Z0-9_]*)="([^"]*)"/g
  let am: RegExpExecArray | null = null
  while ((am = attrRegex.exec(attrs)) !== null) {
    meta[am[1]] = am[2]
  }
  return { body: body, meta: meta }
}

/** channel 入站消息标签：channel_type/source + agent。 */
export function formatChannelInboundLabel(meta: ChannelMeta | null): string {
  if (!meta || typeof meta !== 'object') return ''
  const parts: string[] = []
  const channelName = meta.channel_type || meta.source || ''
  if (channelName) parts.push(channelName)
  if (meta.agent) parts.push('agent=' + meta.agent)
  return parts.join(' · ')
}

/** 取用户消息原始文本：优先给定 contentBlocks，否则读 message.content。 */
export function getRawUserMessageText(
  m: unknown,
  contentBlocks: unknown,
): string {
  if (contentBlocks) {
    return contentToPlainText(contentBlocks).trim()
  }
  const msg = m as ChatMessage | null
  if (!msg || msg.type !== 'user') return ''
  const inner = msg.message
  if (inner && inner.content !== undefined) {
    return contentToPlainText(inner.content).trim()
  }
  return ''
}

/**
 * 与 messages.shouldShowUserMessage 一致：isMeta 为系统/Skill 注入，进模型但不展示。
 * channel 入站（正文含 <channel> 包裹）仍展示。
 */
export function shouldShowWsUserMessage(m: unknown): boolean {
  const msg = m as ChatMessage | null
  if (!msg || msg.type !== 'user') return false
  if (msg.isMeta === true) {
    const raw = getRawUserMessageText(m, null)
    return unwrapChannelWrappedText(raw).meta != null
  }
  return true
}

/** 用户提问的文本块；工具结果与 isMeta 注入为空串。 */
function userPromptText(m: unknown): string {
  const msg = m as ChatMessage | null
  if (!msg || msg.type !== 'user' || msg.isMeta === true) return ''
  return getMessageContentBlocks(m)
    .filter((block) => block?.type === 'text' && typeof block.text === 'string')
    .map((block) => String(block.text).trim())
    .join(' ')
    .trim()
}

const COMMAND_NAME = /<command-name>\/?([\s\S]*?)<\/command-name>/
const COMMAND_ARGS = /<command-args>([\s\S]*?)<\/command-args>/

function hasToolBlock(m: unknown): boolean {
  return getMessageContentBlocks(m).some((block) => block?.type === 'tool_use' || block?.type === 'tool_result')
}

/**
 * 撤回目标：最近一轮用户输入在 main run 的起始下标，及回填到输入框的文字。
 * 技能轮从命令卡起撤回，回填 `/name args`。最近一轮已调用工具或来自 channel 入站时不提供撤回。
 */
export function findRecallTarget(
  buffer: ReadonlyArray<{ message: unknown; scheduledTrigger?: boolean } | null>,
): { index: number; text: string } | null {
  for (let i = buffer.length - 1; i >= 0; i--) {
    if (buffer[i]?.scheduledTrigger) continue
    if (hasToolBlock(buffer[i]?.message)) return null
    const text = userPromptText(buffer[i]?.message)
    if (!text) continue
    if (unwrapChannelWrappedText(text).meta) return null
    const card = i > 0 ? userPromptText(buffer[i - 1]?.message).match(COMMAND_NAME) : null
    if (!card) return { index: i, text }
    const args = userPromptText(buffer[i - 1]?.message).match(COMMAND_ARGS)
    return { index: i - 1, text: `/${card[1].trim()} ${args ? args[1].trim() : ''}`.trim() }
  }
  return null
}

/** 过滤 resume 合成 assistant 占位；空文本不展示。 */
export function shouldShowWsAssistantBody(body: unknown): boolean {
  const trimmed = typeof body === 'string' ? body.trim() : ''
  if (!trimmed) return false
  return !WS_SYNTHETIC_ASSISTANT_TEXTS.has(trimmed)
}

/** 取消息正文：user/assistant 读 message.content，system 读 content 字符串。 */
export function extractMessageBody(m: unknown): string {
  const msg = m as ChatMessage | null
  if (!msg || typeof msg !== 'object') return ''
  const t = msg.type
  if (t === 'user' || t === 'assistant') {
    const inner = msg.message
    if (inner && inner.content !== undefined) {
      const plain = contentToPlainText(inner.content)
      if (t === 'user') {
        return unwrapChannelWrappedText(plain).body
      }
      return plain
    }
  }
  if (t === 'system') return extractSystemMessageText(msg)
  return ''
}

/** 系统错误气泡正文：优先顶层 content，其次 api_error，再读嵌套 content 块。 */
export function extractSystemMessageText(m: unknown): string {
  const msg = m as ChatMessage | null
  if (!msg || typeof msg !== 'object' || msg.type !== 'system') return ''
  if (typeof msg.content === 'string' && msg.content.trim()) return msg.content.trim()
  if (msg.subtype === 'api_error') {
    const api = extractApiErrorText(msg)
    if (api) return api
  }
  return contentToPlainText(getMessageContentBlocks(msg)).trim()
}

/** 从 api_error 系统消息逐层解析出可读错误文案；附带重试计数与 HTTP status 前缀。 */
export function extractApiErrorText(m: unknown): string {
  const msg = m as
    | (ChatMessage & { error?: unknown; retryAttempt?: unknown; maxRetries?: unknown })
    | null
  if (!msg || msg.type !== 'system' || msg.subtype !== 'api_error') return ''
  const root = msg.error as Record<string, unknown> | null
  if (!root || typeof root !== 'object') return 'LLM API 请求失败'

  let text = ''
  const err1 = root.error as Record<string, unknown> | undefined
  const err2 = err1?.error as Record<string, unknown> | undefined
  const err3 = err2?.error as Record<string, unknown> | undefined
  const candidates = [root.message, err1?.message, err2?.message, err3?.message]
  for (let i = 0; i < candidates.length; i++) {
    const c = candidates[i]
    if (typeof c === 'string' && c.trim()) {
      text = c.trim()
      break
    }
  }
  if (!text) text = 'LLM API 请求失败'

  const jsonMatch = text.match(/\{[\s\S]*\}$/)
  if (jsonMatch) {
    try {
      const parsed = JSON.parse(jsonMatch[0])
      const inner = parsed.error || parsed
      if (inner && typeof inner.message === 'string' && inner.message.trim()) {
        const code = inner.code != null ? '（' + inner.code + '）' : ''
        text = inner.message.trim() + code
      }
    } catch {
      /* 非 JSON 后缀则保留原始 message */
    }
  }

  const attempt = Number.isFinite(msg.retryAttempt) ? (msg.retryAttempt as number) : null
  const max = Number.isFinite(msg.maxRetries) ? (msg.maxRetries as number) : null
  if (attempt != null && max != null) {
    text += ' [重试 ' + attempt + '/' + max + ']'
  }
  if (typeof root.status === 'number') {
    text = 'HTTP ' + root.status + ': ' + text
  }
  return text
}

/**
 * run 折叠头预览：把任意事件（conversation/source）提取为可展示文本，
 * 保证折叠态信息密度足够，点击后再展开完整消息列表。
 */
export function extractRunPreviewText(
  ev: TranscriptTimelineEvent,
  pairMap: ToolPairMap | null,
): string {
  if (!ev || typeof ev !== 'object') return ''
  if (ev.kind === 'source') {
    const msg = ev.payload as TranscriptSourceAgentMessage | null
    return msg && typeof msg.text === 'string' ? msg.text.trim() : ''
  }
  const toolPreview = extractToolPreviewFromEvent(ev, pairMap)
  if (toolPreview) return toolPreview
  const item = ev.payload as TranscriptRunMessage | null
  const m = (item && item.message ? item.message : null) as ChatMessage | null
  if (!m) return ''
  if (m.type === 'user' && !shouldShowWsUserMessage(m)) return ''
  if (m.type === 'user' || m.type === 'assistant') {
    const blocks = getMessageContentBlocks(m)
    const nonTool = blocks.filter(
      (b) => b && b.type !== 'tool_use' && b.type !== 'tool_result',
    )
    if (nonTool.length > 0) {
      const plain = contentToPlainText(nonTool).trim()
      if (m.type === 'user') {
        return unwrapChannelWrappedText(plain).body.trim()
      }
      return plain
    }
    return extractMessageBody(m).trim()
  }
  if (m.type === 'system') {
    if (m.subtype === 'api_error') {
      const apiText = extractApiErrorText(m)
      if (apiText) return apiText
    }
    if (typeof m.content === 'string') return m.content.trim()
    try {
      return JSON.stringify(m).slice(0, 800).trim()
    } catch {
      return ''
    }
  }
  return ''
}
