import {
  memo,
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  type ReactNode,
} from 'react'
import { EmptyState, LoadingState } from '@/shared/ui'
import { handleChatFileLinkClick } from './chatFileLinkClick'
import { ChatRecallContext, ChatSessionIdContext } from './ChatTimelineMessage'
import type { ChatTimelineBlock } from './timelineTypes'
import { TimelineUnit, timelineUnitKey } from './ChatTimelineUnits'
import { ChatTurnStages } from './ChatTurnStages'
import { chatSessions } from './session/chatSessions'
import { useChatSession } from './session/hooks'

const TimelineBlock = memo(function TimelineBlock({
  block,
}: {
  block: ChatTimelineBlock
}) {
  return (
    <div className="chat-run-group">
      <div className="chat-msg-label">{block.summary}</div>
      <div className="chat-run-group-body">
        {block.units.map((unit, index) => (
          <TimelineUnit
            key={timelineUnitKey(unit, index)}
            unit={unit}
          />
        ))}
      </div>
    </div>
  )
})

/** 聊天消息区：渲染一个会话的时间线与回合状态行。 */
export function ChatThread({
  sessionId,
  footer,
  tailKey,
  fillViewport = true,
}: {
  sessionId: string
  footer?: ReactNode
  /** 末尾附加内容变化时，跟随时滚到底。 */
  tailKey?: string
  /**
   * 首屏装不满时是否自动上翻补页。
   * 主列默认开；执行页签关掉，只在用户滚到顶时再 loadOlder。
   */
  fillViewport?: boolean
}) {
  const view = useChatSession(sessionId)
  const timeline = view.timeline
  const stage = view.turn === 'idle' ? null : view.stage
  const threadRef = useRef<HTMLDivElement>(null)
  const landedSession = useRef('')
  const recall = useCallback(() => {
    void chatSessions.recall(sessionId)
  }, [sessionId])

  useLayoutEffect(() => {
    const el = threadRef.current
    if (!el || timeline.mode === 'loading') return
    const justOpened = landedSession.current !== sessionId
    if (justOpened || timeline.scrollToBottom) {
      el.scrollTop = el.scrollHeight
    }
    if (timeline.mode === 'content') landedSession.current = sessionId
    // 工具折叠后首屏常装不满：滚不动就触达不到 loadOlder，继续上翻并钉在底部。
    if (!fillViewport) return
    if (timeline.mode !== 'content' || !view.hasMoreHistory) return
    if (el.scrollHeight > el.clientHeight + 8) return
    void chatSessions.ensure(sessionId).loadOlder({ pinBottom: true })
  }, [
    sessionId,
    timeline.mode,
    timeline.revision,
    timeline.scrollToBottom,
    stage,
    tailKey,
    view.hasMoreHistory,
    fillViewport,
  ])

  useEffect(() => {
    const el = threadRef.current
    if (!el) return
    const session = chatSessions.ensure(sessionId)
    const unbind = session.bindScroll(el)
    const onScroll = () => {
      // 贴底（含装不满顶底重合）只跟随最新，不上翻；只有真正离开底部且靠近顶才 loadOlder。
      if (el.scrollHeight - (el.scrollTop + el.clientHeight) <= 48) return
      if (el.scrollTop > 48) return
      void session.loadOlder()
    }
    el.addEventListener('scroll', onScroll)
    return () => {
      el.removeEventListener('scroll', onScroll)
      unbind()
    }
  }, [sessionId])

  const statusText = view.turn !== 'idle' ? view.retryLabel : view.notice
  const status = statusText ? (
    <div className={'conn-status' + (view.turn !== 'idle' ? ' running' : ' err')}>
      <span key={statusText} className="conn-status-label">
        {statusText}
      </span>
    </div>
  ) : null

  return (
    <ChatSessionIdContext.Provider value={sessionId}>
      <ChatRecallContext.Provider value={recall}>
      <div
        ref={threadRef}
        className="chat-thread"
        data-session-id={sessionId}
        aria-live="polite"
        onClick={handleChatFileLinkClick}
      >
        {timeline.mode === 'loading' ? (
          <LoadingState className="chat-loading">加载中</LoadingState>
        ) : timeline.mode === 'placeholder' ? (
          <>
            <EmptyState className="chat-placeholder">
              连接后将在此展示对话（Markdown 渲染）
            </EmptyState>
            <ChatTurnStages stage={stage} />
            {status}
            {footer}
          </>
        ) : (
          <>
            {view.hasMoreHistory ? (
              <button
                type="button"
                className="chat-load-older"
                onClick={() => void chatSessions.ensure(sessionId).loadOlder()}
              >
                加载更早
              </button>
            ) : null}
            {timeline.blocks.map((block) => (
              <TimelineBlock key={block.key} block={block} />
            ))}
            {timeline.streams.map((stream) => (
              <div
                key={stream.key}
                className="chat-msg chat-msg-assistant chat-streaming"
              >
                <div className="chat-msg-label">
                  {stream.label}
                  <span className="stream-pulse" />
                </div>
                <div
                  className="chat-md"
                  dangerouslySetInnerHTML={{ __html: stream.html }}
                />
              </div>
            ))}
            <ChatTurnStages stage={stage} />
            {status}
            {footer}
          </>
        )}
      </div>
      </ChatRecallContext.Provider>
    </ChatSessionIdContext.Provider>
  )
}
