/** 消息列表末尾状态行：当前阶段。 */
export type ChatTurnStage = {
  /** 当前阶段起点（毫秒）；权威来自服务端 startedAt，刷新后继续累加。 */
  startedAt: number
  phase: string
  toolName: string
}

/** 解析服务端阶段起点；缺省返回 0。 */
export function parseTurnStageStartedAt(raw: unknown): number {
  if (typeof raw === 'number' && Number.isFinite(raw) && raw > 0) {
    return raw < 1e12 ? Math.floor(raw * 1000) : Math.floor(raw)
  }
  if (typeof raw === 'string') {
    const text = raw.trim()
    if (!text) return 0
    const asNum = Number(text)
    if (Number.isFinite(asNum) && asNum > 0) {
      return asNum < 1e12 ? Math.floor(asNum * 1000) : Math.floor(asNum)
    }
    const parsed = Date.parse(text)
    return Number.isFinite(parsed) ? parsed : 0
  }
  return 0
}

export function shouldRecordTurnPhase(phase: string): boolean {
  const p = String(phase || '').trim()
  return !!p && p !== 'idle' && p !== 'running'
}

function isToolCallPhase(phase: string): boolean {
  const p = String(phase || '').trim()
  return p === 'executing_tools' || p === 'tool_call' || p === 'tool_result'
}

export function resolveTurnStageToolName(
  phase: string,
  incoming: string,
  previous: string,
): string {
  const next = String(incoming || '').trim()
  if (next) return next
  if (!isToolCallPhase(phase)) return ''
  return String(previous || '').trim()
}

const queuedOkCurrent = new Set([
  '',
  'queued',
  'waiting_background',
  'loading_context',
  'idle',
  'aborting',
  'running',
])

/** 迟到 queued 可覆盖乐观「加载上下文」，但不能盖住已经在调模型/思考/工具的阶段。 */
export function shouldAcceptQueuedPhase(current: string): boolean {
  return queuedOkCurrent.has(String(current || '').trim())
}

/** 当前阶段已持续：`0:12` / `1:05:03`。 */
export function formatTurnStageElapsed(startedAt: number, now = Date.now()): string {
  const start = Number.isFinite(startedAt) ? startedAt : now
  const sec = Math.max(0, Math.floor((now - start) / 1000))
  const h = Math.floor(sec / 3600)
  const m = Math.floor((sec % 3600) / 60)
  const s = sec % 60
  const pad = (n: number) => (n < 10 ? '0' + n : String(n))
  if (h > 0) return h + ':' + pad(m) + ':' + pad(s)
  return m + ':' + pad(s)
}

const phaseLabels: Record<string, string> = {
  loading_context: '加载上下文',
  queued: '排队中',
  waiting_background: '等待后台任务',
  calling_model: '调用模型',
  thinking: '思考中',
  streaming: '回复中',
  executing_tools: '执行工具',
  tool_call: '调用工具',
  tool_result: '工具结果',
  aborting: '正在中断',
  resuming: '正在恢复',
}

/** 操作栏 / 状态行可用宽度有限：mcp / plugin 长名收成末段，再按字数截断。 */
const STATUS_TOOL_MAX = 18

function compactTurnStageDetail(text: string): string {
  const raw = String(text || '').trim()
  if (!raw) return ''
  let shown = raw
  if (raw.startsWith('mcp__')) {
    const rest = raw.slice('mcp__'.length)
    const sep = rest.indexOf('__')
    shown = sep > 0 ? rest.slice(sep + 2) || rest.slice(0, sep) : rest || raw
  } else if (raw.includes('__') && !/\s/.test(raw)) {
    const parts = raw.split('__').filter(Boolean)
    shown = parts[parts.length - 1] || raw
  }
  if (shown.length <= STATUS_TOOL_MAX) return shown
  return shown.slice(0, STATUS_TOOL_MAX - 1) + '…'
}

function turnStageLabel(stage: ChatTurnStage): string {
  const tool = String(stage.toolName || '').trim()
  if (tool) return tool
  const phase = String(stage.phase || '').trim()
  return phaseLabels[phase] || phase
}

/** 状态行全文（悬停 title / aria）。 */
export function formatTurnStageLineFull(stage: ChatTurnStage): string {
  return turnStageLabel(stage)
}

/** 状态行：只写在干什么；工具名已截断，适合操作栏窄位。 */
export function formatTurnStageLine(stage: ChatTurnStage): string {
  return compactTurnStageDetail(turnStageLabel(stage))
}
