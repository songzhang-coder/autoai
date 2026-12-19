import type { ReactNode } from 'react'
import { Badge } from '@/shared/ui'
import type { ChatTimelineSnapshot } from '@/features/chat/timelineTypes'
import type { BotTask } from '../botListApi'
import {
  liveBotTipEntries,
  projectBotEntries,
  type BotTimelineEntry,
} from './projectBotEntries'

export function tipFromView(timeline: ChatTimelineSnapshot, live: boolean): BotTimelineEntry[] {
  if (!timeline.pendingEcho && !live) return []
  return liveBotTipEntries(projectBotEntries(timeline, live), live)
}

export function isNearBottom(el: HTMLElement): boolean {
  return el.scrollHeight - (el.scrollTop + el.clientHeight) <= 24
}

export function footBits(bits: Array<string | false | null | undefined>): string {
  return bits.filter((bit): bit is string => !!bit && !!String(bit).trim()).join(' · ')
}

export function roundKindLabel(entry: BotTimelineEntry): string {
  if (entry.kind === 'user') return ''
  return entry.title || ''
}

export function taskStatus(
  task: BotTask,
  stopping: boolean,
): { label: string; tone: 'accent' | 'muted' | 'danger' | 'warn' } | null {
  if (stopping) return { label: '正在停止', tone: 'warn' }
  if (task.running) return { label: '进行中', tone: 'accent' }
  if (String(task.status || '').trim() === 'failed') return { label: '失败', tone: 'danger' }
  return { label: '已结束', tone: 'muted' }
}

export function ImBubble({
  align,
  kindClass,
  live,
  pending,
  lead,
  outcome,
  meta,
  status,
  onOpen,
  action,
}: {
  align: 'left' | 'right' | 'center'
  kindClass: string
  live?: boolean
  pending?: boolean
  lead: string
  outcome?: string
  meta: string
  status?: { label: string; tone: 'accent' | 'muted' | 'danger' | 'warn' } | null
  onOpen?: () => void
  action?: ReactNode
}) {
  const bubbleClass =
    'host-bot-im-bubble' +
    (live ? ' is-live' : '') +
    (pending ? ' is-pending' : '') +
    (kindClass ? ' ' + kindClass : '')
  const body = (
    <>
      {lead ? <span className="host-bot-im-lead">{lead}</span> : null}
      {outcome ? <span className="host-bot-im-outcome">{outcome}</span> : null}
    </>
  )
  return (
    <li
      className={
        'host-bot-im-row is-' +
        align +
        (live ? ' is-live' : '') +
        (pending ? ' is-pending' : '') +
        (kindClass ? ' ' + kindClass : '')
      }
    >
      <div className="host-bot-im-col">
        {onOpen ? (
          <button type="button" className={bubbleClass} onClick={onOpen}>
            {body}
          </button>
        ) : (
          <div className={bubbleClass}>{body}</div>
        )}
        {meta || status || action ? (
          <div className="host-bot-im-foot">
            {meta ? <span className="host-bot-im-meta">{meta}</span> : null}
            {status ? (
              <Badge tone={status.tone} className="host-bot-im-status">
                {status.label}
              </Badge>
            ) : null}
            {action}
          </div>
        ) : null}
      </div>
    </li>
  )
}

