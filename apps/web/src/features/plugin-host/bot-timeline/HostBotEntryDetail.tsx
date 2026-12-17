import { useLayoutEffect, useMemo, useRef, type ReactNode } from 'react'
import { handleChatFileLinkClick } from '@/features/chat/chatFileLinkClick'
import { TimelineMessage, TimelineUnit, timelineUnitKey } from '@/features/chat/ChatTimelineUnits'
import type { ChatTimelineMessage, ChatTimelineSnapshot, ChatTimelineUnit } from '@/features/chat/timelineTypes'
import { projectBotEntries, type BotTimelineEntry } from './projectBotEntries'

function unitsSnapshot(units: readonly ChatTimelineUnit[]): ChatTimelineSnapshot {
  return {
    mode: 'content',
    blocks: [
      {
        key: 'detail',
        runId: 'detail',
        summary: '',
        preview: '',
        main: true,
        scheduled: false,
        units: [...units],
      },
    ],
    pendingEcho: null,
    streams: [],
    scrollToBottom: false,
    revision: 1,
  }
}

function MessageBubble({
  align,
  kindClass,
  label,
  children,
}: {
  align: 'left' | 'right'
  kindClass: string
  label?: string
  children: ReactNode
}) {
  return (
    <li className={'host-bot-im-row is-' + align + (kindClass ? ' ' + kindClass : '')}>
      <div className="host-bot-im-col">
        <div className="host-bot-im-bubble host-bot-detail-bubble">
          {label ? <span className="host-bot-detail-bubble-label">{label}</span> : null}
          <div className="host-bot-detail-bubble-body">{children}</div>
        </div>
      </div>
    </li>
  )
}

function messageBody(message: ChatTimelineMessage): ReactNode {
  if (message.renderAsMarkdown && message.html) {
    return <div className="chat-md" dangerouslySetInnerHTML={{ __html: message.html }} />
  }
  return <div className="chat-user-body">{message.text}</div>
}

function firstMessage(units: readonly ChatTimelineUnit[]): ChatTimelineMessage | null {
  for (const unit of units) {
    if (unit.kind === 'message') return unit
  }
  return null
}

/** bot 段：每条助手正文单独成泡，工具行夹在中间。 */
function BotDetailUnits({ units }: { units: readonly ChatTimelineUnit[] }) {
  return (
    <>
      {units.map((unit, index) => {
        const key = timelineUnitKey(unit, index)
        if (unit.kind === 'message' && unit.type === 'assistant') {
          return (
            <MessageBubble key={key} align="left" kindClass="is-bot">
              {messageBody(unit)}
            </MessageBubble>
          )
        }
        if (unit.kind === 'message' && (unit.type === 'user' || unit.type === 'beat' || unit.type === 'system')) {
          const notice = unit.type !== 'user'
          return (
            <MessageBubble
              key={key}
              align="right"
              kindClass={notice ? 'is-notice' : 'is-user'}
              label={notice ? unit.label || (unit.type === 'system' ? '系统' : 'Wake') : undefined}
            >
              {messageBody(unit)}
            </MessageBubble>
          )
        }
        if (unit.kind === 'message' && unit.type === 'thinking') {
          return (
            <li key={key} className="host-bot-im-row is-left host-bot-detail-tool-row">
              <div className="host-bot-im-col">
                <TimelineMessage message={unit} detailView />
              </div>
            </li>
          )
        }
        return (
          <li key={key} className="host-bot-im-row is-left host-bot-detail-tool-row">
            <div className="host-bot-im-col">
              <TimelineUnit unit={unit} detailView />
            </div>
          </li>
        )
      })}
    </>
  )
}

function DetailEntry({ entry }: { entry: BotTimelineEntry }) {
  if (entry.kind === 'notice' || entry.kind === 'user') {
    const message = firstMessage(entry.units)
    return (
      <MessageBubble
        align="right"
        kindClass={entry.kind === 'notice' ? 'is-notice' : 'is-user'}
        label={entry.kind === 'notice' ? entry.title || '系统' : undefined}
      >
        {message ? messageBody(message) : entry.lead || entry.outcome || '…'}
      </MessageBubble>
    )
  }
  return <BotDetailUnits units={entry.units} />
}

/**
 * 点开一行：按 IM 气泡重投影。
 * 游标若带进醒来/用户/多段助手，也拆成独立气泡，不再糊成一条 transcript。
 */
export function HostBotEntryDetail({ entry }: { entry: BotTimelineEntry }) {
  const threadRef = useRef<HTMLDivElement>(null)
  const bubbles = useMemo(
    () => projectBotEntries(unitsSnapshot(entry.units), !!entry.live),
    [entry.units, entry.live],
  )

  useLayoutEffect(() => {
    const el = threadRef.current
    if (!el) return
    const toLatest = () => {
      el.scrollTop = el.scrollHeight
    }
    toLatest()
    const frame = requestAnimationFrame(toLatest)
    return () => cancelAnimationFrame(frame)
  }, [entry.id, bubbles.length])

  return (
    <div
      ref={threadRef}
      className="chat-thread host-bot-detail-thread"
      onClick={handleChatFileLinkClick}
    >
      {bubbles.length === 0 ? (
        <div className="host-bot-detail-empty">这一拍还没有内容</div>
      ) : (
        <ol className="host-bot-im host-bot-detail-im">
          {bubbles.map((bubble) => (
            <DetailEntry key={bubble.id} entry={bubble} />
          ))}
        </ol>
      )}
    </div>
  )
}
