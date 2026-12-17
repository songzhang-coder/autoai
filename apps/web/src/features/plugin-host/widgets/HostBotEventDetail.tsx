/**
 * composer meta：当前回合状态入口。
 * 点开由宿主打开「执行」插件页签（与长任务同一套 HostBotChildDetail）。
 */

import { Codicon, DS_ICON_SM } from '@/shared/ui'
import type { ChatTurnStage } from '@/features/chat/turnStage'
import {
  formatTurnStageLine,
  formatTurnStageLineFull,
} from '@/features/chat/turnStage'

export type HostBotEventDetailSnapshot = {
  turn: string
  stage: ChatTurnStage | null
  notice?: string
}

function statusFallback(snap: HostBotEventDetailSnapshot | null | undefined): string {
  const turn = String(snap?.turn || '').trim()
  if (turn === 'aborting') return '正在停止'
  if (turn && turn !== 'idle') return '进行中'
  const notice = String(snap?.notice || '').trim()
  return notice || '空闲'
}

function statusLine(snap: HostBotEventDetailSnapshot | null | undefined): string {
  const stage = snap?.stage || null
  if (stage) return formatTurnStageLine(stage)
  return statusFallback(snap)
}

function statusLineFull(snap: HostBotEventDetailSnapshot | null | undefined): string {
  const stage = snap?.stage || null
  if (stage) return formatTurnStageLineFull(stage)
  return statusFallback(snap)
}

function statusBusy(snap: HostBotEventDetailSnapshot | null | undefined): boolean {
  const turn = String(snap?.turn || '').trim()
  return !!turn && turn !== 'idle'
}

type HostBotEventDetailButtonProps = {
  snapshot?: HostBotEventDetailSnapshot | null
  active?: boolean
  onClick: () => void
}

/** composer meta：当前在干什么；点开右侧执行页签。 */
export function HostBotEventDetailButton({
  snapshot,
  active = false,
  onClick,
}: HostBotEventDetailButtonProps) {
  const busy = statusBusy(snapshot)
  const line = statusLine(snapshot)
  const full = statusLineFull(snapshot)
  return (
    <button
      type="button"
      className={
        'host-turn-status-btn' +
        (active ? ' is-active' : '') +
        (busy ? ' is-busy' : '') +
        (!busy ? ' is-empty' : '')
      }
      aria-label={full}
      aria-pressed={active}
      title={full}
      onClick={onClick}
    >
      <Codicon name={busy ? 'sync' : 'debug-breakpoint-log'} size={DS_ICON_SM} spin={busy} />
      <span className="host-turn-status-btn-label">{line}</span>
    </button>
  )
}
