/** 会话时间线的可序列化快照类型：ChatSession 产出，React 渲染。 */

export type ChatTimelineMessage = {
  kind: 'message'
  type: 'user' | 'assistant' | 'system' | 'source' | 'thinking' | 'beat'
  label: string
  text: string
  html: string
  renderAsMarkdown: boolean
  scheduled: boolean
  pending: boolean
  channelInbound: boolean
  /** 本会话最近一条用户输入：气泡上提供「撤回」。 */
  recallable?: boolean
  /** 落盘时间，岗位时间线按这个把长任务插进轮次之间。 */
  at?: string
}

export type ChatTimelineTool = {
  kind: 'tool'
  toolUseId: string
  name: string
  /** 折叠列表标题：快照时已算好（reason || 入参一行） */
  listTitle: string
  summary: string
  statusLabel: string
  statusClass: string
  /** 进行中：tool_use.startedAt，行内按秒刷新 statusLabel */
  startedAt?: string
  input: string
  liveOutput: string
  result: string
  scheduled: boolean
  /** 工具行是否默认展开（会话与详情弹窗均默认折叠） */
  defaultOpen?: boolean
  /** 详情视图使用不截断的 pre 样式 */
  fullPre?: boolean
  /** tool_result 附带截图（Computer Use） */
  images?: Array<{ mime: string; dataUrl: string }>
  /** 历史摘要：展开时按 cursor 拉 full 详情 */
  historySummary?: boolean
  historyCursor?: string
  sessionId?: string
}

/** 会话时间线：相邻工具行折叠组，默认只露最后一次，可展开看前面的调用。 */
export type ChatTimelineToolGroup = {
  kind: 'toolGroup'
  hidden: ChatTimelineTool[]
  last: ChatTimelineTool
}

export type ChatTimelineUnit =
  | ChatTimelineMessage
  | ChatTimelineTool
  | ChatTimelineToolGroup

export type ChatTimelineBlock = {
  key: string
  runId: string
  summary: string
  preview: string
  main: boolean
  scheduled: boolean
  units: ChatTimelineUnit[]
}

export type ChatTimelineStream = {
  key: string
  label: string
  html: string
}

/** 会话时间线快照；React 是唯一 DOM 写入者。 */
export type ChatTimelineSnapshot = {
  mode: 'loading' | 'placeholder' | 'content'
  blocks: ChatTimelineBlock[]
  pendingEcho: ChatTimelineMessage | null
  streams: ChatTimelineStream[]
  scrollToBottom: boolean
  revision: number
}
