/**
 * 宿主内置「执行」页签：状态 / 长任务详细共用 HostBotChildDetail。
 * 页签已有标题，页内只在进行中或有提示时留一条状态。
 * typeId = builtin:session-detail:<sessionId>，同会话复用同一页签。
 */

import { useEffect } from 'react'
import { formatTurnStageLine } from '@/features/chat/turnStage'
import { useChatSession } from '@/features/chat/session/hooks'
import type { HostTabType } from '../hostContentTabs'
import { pinHostChatSession, unpinHostChatSession } from '../hostChatBind'
import { HostBotChildDetail } from '../bot-timeline/HostBotChildDetail'
import { HostMetaTabShell } from './HostMetaTabs'

export const SESSION_DETAIL_TAB_TYPE_ID = 'builtin:session-detail'

export const SESSION_DETAIL_TAB_TYPE: HostTabType = {
  id: SESSION_DETAIL_TAB_TYPE_ID,
  title: '执行',
  icon: 'debug-console',
}

/** 某会话执行页签的 typeId。 */
export function sessionDetailTypeId(sessionId: string): string {
  const sid = String(sessionId || '').trim()
  return sid ? SESSION_DETAIL_TAB_TYPE_ID + ':' + sid : SESSION_DETAIL_TAB_TYPE_ID
}

/** 从执行页签 typeId 取出会话 id。 */
export function sessionIdFromDetailType(typeId: string): string {
  const id = String(typeId || '').trim()
  const prefix = SESSION_DETAIL_TAB_TYPE_ID + ':'
  return id.startsWith(prefix) ? id.slice(prefix.length).trim() : ''
}

/** 是否为执行页签（含带会话后缀的实例）。 */
export function isSessionDetailTabType(typeId: string): boolean {
  const id = String(typeId || '').trim()
  return id === SESSION_DETAIL_TAB_TYPE_ID || !!sessionIdFromDetailType(id)
}

/** 打开/复用某会话执行页签时用的类型（id 已带 sessionId）。 */
export function sessionDetailTabType(sessionId: string, title?: string): HostTabType {
  const sid = String(sessionId || '').trim()
  const label = String(title || '').trim()
  return {
    id: sessionDetailTypeId(sid),
    title: label || SESSION_DETAIL_TAB_TYPE.title,
    icon: SESSION_DETAIL_TAB_TYPE.icon,
  }
}

type HostSessionDetailPanelProps = {
  sessionId: string
  migrating?: boolean
  /** 长任务保留纠正输入；本尊状态页签主列已有输入框时关掉。 */
  showComposer?: boolean
  /** 页签顶栏标题；缺省为「执行」。 */
  title?: string
}

/** 插件列内的执行详情：与长任务同一套 HostBotChildDetail（ChatThread 会话内容）。 */
export function HostSessionDetailPanel({
  sessionId,
  migrating = false,
  showComposer = true,
  title,
}: HostSessionDetailPanelProps) {
  const sid = String(sessionId || '').trim()
  const view = useChatSession(sid)
  const running = view.turn !== 'idle'
  const liveLabel = migrating
    ? '迁移中'
    : view.turn === 'aborting'
      ? '正在停止'
      : running
        ? view.stage
          ? formatTurnStageLine(view.stage)
          : '进行中'
        : String(view.notice || '').trim()

  useEffect(() => {
    if (!sid) return
    pinHostChatSession(sid)
    return () => unpinHostChatSession(sid)
  }, [sid])

  if (!sid) return null
  return (
    <HostMetaTabShell
      title={String(title || '').trim() || '执行'}
      icon="debug-console"
      toolbar={false}
      bodyClassName="is-session"
    >
      {liveLabel ? (
        <div className={'host-session-live' + (running ? ' is-running' : '')}>{liveLabel}</div>
      ) : null}
      <HostBotChildDetail
        sessionId={sid}
        migrating={migrating}
        showComposer={showComposer}
      />
    </HostMetaTabShell>
  )
}
