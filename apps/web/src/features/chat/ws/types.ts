import type { ChatTimelineUnit } from '../timelineTypes'

/** compact 回放有序终态快照中的单条消息。 */
export type SessionReplayHistoryMessage = {
  runId?: string
  index?: number
  message?: unknown
  ts?: string
  messageStage?: string
  scheduledTrigger?: boolean
  beat?: string
  agentName?: string
  turnId?: string
  cursor?: string
  /** 列表摘要：工具无入参/结果。 */
  summary?: boolean
}

/** 单页 compact 回放 API 响应（parseApiResponse 解包后）。 */
export type SessionReplayPage = {
  /** 本页有序终态快照（展开详情 / 兼容旧路径）。 */
  messages: SessionReplayHistoryMessage[]
  /** 后端已聚合的列表主字段（执行页签直接渲染）。 */
  units: ChatTimelineUnit[]
  hasMore: boolean
  nextBefore: string
}
