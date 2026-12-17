import { chatWorkspaceFacade } from '@/features/workbench/facade/ChatWorkspaceFacade'
import type { ChatTimelineUnit } from '@/features/chat/timelineTypes'
import { applyHistoryMessagesChunked } from '@/features/chat/ws/sessionReplayApi'
import { ChatTranscriptStore } from '@/features/chat/ws/ChatTranscriptStore'
import { fetchBotRoundMessages } from './botRailApi'
import { flattenTimelineUnits } from './projectBotEntries'

/**
 * 点开一轮：拉 from…before 原文。
 * 详情里再 projectBotEntries 拆成独立气泡；这里保留完整 unit 流，避免多段被捏成一条。
 */
export async function loadBotRoundUnits(opts: {
  sessionId: string
  from?: string
  before?: string
  signal?: AbortSignal
}): Promise<ChatTimelineUnit[]> {
  const messages = await fetchBotRoundMessages({
    sessionId: opts.sessionId,
    from: opts.from,
    before: opts.before,
    signal: opts.signal,
  })
  const store = new ChatTranscriptStore()
  const applied = await applyHistoryMessagesChunked(messages, {
    shouldContinue: () => !opts.signal?.aborted,
    currentAgent: chatWorkspaceFacade.getUserId(),
    store,
  })
  if (!applied) return []
  const timeline = store.buildTimeline(
    {
      pendingUserEcho: null,
      loading: false,
      scrollToBottom: false,
      currentAgent: chatWorkspaceFacade.getUserId(),
      operatedFiles: [],
    },
    {
      isSessionTurnActive: () => false,
      getToolProgress: () => null,
      clearToolProgress: () => {},
    },
  )
  return flattenTimelineUnits(timeline)
}
