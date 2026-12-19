import {
  contentToPlainText,
  toolInputSummary,
  type ContentBlock,
} from './ChatTranscriptParse'
import type { ChatTranscriptSnapshotRuntime } from './ChatTranscriptSnapshot'

/** 工具状态展示文案。 */
export type ToolStatusText = {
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
export function toolStatusText(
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

/** 工具行单行摘要：优先后端 title，否则从入参兜底。 */
export function toolRowLineSummary(callBlock: ContentBlock | null | undefined): string {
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
export function formatToolDetailPre(value: unknown): string {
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
export function formatToolResultContent(content: unknown, _fullDetail?: boolean): string {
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

export function toolResultImages(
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

