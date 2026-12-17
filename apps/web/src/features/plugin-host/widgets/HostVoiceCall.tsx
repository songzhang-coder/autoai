/**
 * composer meta：通话入口（点击即接通）；页签内挂断 + 转写列表。
 * typeId = builtin:voice-call:<sessionId>
 */

import { useEffect, useRef, useState } from 'react'
import { Button, Codicon, DS_ICON_SM } from '@/shared/ui'
import type { HostTabType } from '../hostContentTabs'
import {
  getVoiceCallSnapshot,
  hangupVoiceCall,
  subscribeVoiceCall,
  type VoiceCallSnapshot,
} from '../bot-timeline/voiceCallController'
import {
  subscribeVoiceUtterance,
  type VoiceUtterance,
} from '../bot-timeline/voiceUtteranceLive'
import { HostMetaTabShell } from './HostMetaTabs'

export const VOICE_CALL_TAB_TYPE_ID = 'builtin:voice-call'

export const VOICE_CALL_TAB_TYPE: HostTabType = {
  id: VOICE_CALL_TAB_TYPE_ID,
  title: '通话',
  icon: 'call-outgoing',
}

export function voiceCallTypeId(sessionId: string): string {
  const sid = String(sessionId || '').trim()
  return sid ? VOICE_CALL_TAB_TYPE_ID + ':' + sid : VOICE_CALL_TAB_TYPE_ID
}

export function sessionIdFromVoiceCallType(typeId: string): string {
  const id = String(typeId || '').trim()
  const prefix = VOICE_CALL_TAB_TYPE_ID + ':'
  return id.startsWith(prefix) ? id.slice(prefix.length).trim() : ''
}

export function isVoiceCallTabType(typeId: string): boolean {
  const id = String(typeId || '').trim()
  return id === VOICE_CALL_TAB_TYPE_ID || !!sessionIdFromVoiceCallType(id)
}

export function voiceCallTabType(sessionId: string, title?: string): HostTabType {
  const sid = String(sessionId || '').trim()
  const label = String(title || '').trim()
  return {
    id: voiceCallTypeId(sid),
    title: label || VOICE_CALL_TAB_TYPE.title,
    icon: VOICE_CALL_TAB_TYPE.icon,
  }
}

type HostVoiceCallButtonProps = {
  sessionId: string
  active?: boolean
  onClick: () => void
}

/** composer meta：通话图标；通话中高亮。 */
export function HostVoiceCallButton({
  sessionId,
  active = false,
  onClick,
}: HostVoiceCallButtonProps) {
  const sid = String(sessionId || '').trim()
  const [snap, setSnap] = useState<VoiceCallSnapshot>(() => getVoiceCallSnapshot(sid))

  useEffect(() => {
    setSnap(getVoiceCallSnapshot(sid))
    return subscribeVoiceCall((sessionId, next) => {
      if (sessionId !== sid) return
      setSnap(next)
    })
  }, [sid])

  const live = snap.status === 'live' || snap.status === 'connecting'
  const label =
    snap.status === 'live'
      ? '通话中'
      : snap.status === 'connecting'
        ? '接通中…'
        : snap.status === 'error'
          ? snap.detail || '通话异常'
          : '通话'

  return (
    <button
      type="button"
      className={
        'host-voice-call-btn' +
        (active ? ' is-active' : '') +
        (live ? ' is-live' : '') +
        (snap.status === 'error' ? ' is-error' : '')
      }
      aria-label={label}
      aria-pressed={active}
      title={label}
      onClick={onClick}
    >
      <Codicon name={live ? 'call-incoming' : 'call-outgoing'} size={DS_ICON_SM} />
    </button>
  )
}

type HostVoiceCallPanelProps = {
  sessionId: string
  migrating?: boolean
}

/** 插件列：通话控制 + 本通转写。 */
export function HostVoiceCallPanel({
  sessionId,
  migrating = false,
}: HostVoiceCallPanelProps) {
  const sid = String(sessionId || '').trim()
  const [snap, setSnap] = useState<VoiceCallSnapshot>(() => getVoiceCallSnapshot(sid))
  const [rows, setRows] = useState<VoiceUtterance[]>([])
  const listRef = useRef<HTMLUListElement | null>(null)
  const stickBottom = useRef(true)

  useEffect(() => {
    setSnap(getVoiceCallSnapshot(sid))
    setRows([])
    return subscribeVoiceCall((sessionId, next) => {
      if (sessionId !== sid) return
      setSnap(next)
      if (next.status === 'idle') setRows([])
    })
  }, [sid])

  useEffect(() => {
    if (!sid) return
    return subscribeVoiceUtterance((sessionId, row) => {
      if (sessionId !== sid) return
      setRows((prev) => {
        if (prev.some((item) => item.id === row.id)) return prev
        return [...prev, row]
      })
    })
  }, [sid])

  useEffect(() => {
    const el = listRef.current
    if (!el || !stickBottom.current) return
    el.scrollTop = el.scrollHeight
  }, [rows.length, snap.status])

  const callBusy = snap.status === 'connecting' || snap.status === 'live'
  const liveLabel =
    snap.status === 'live'
      ? '通话中'
      : snap.status === 'connecting'
        ? '接通中'
        : snap.status === 'error'
          ? '异常'
          : ''

  return (
    <HostMetaTabShell title="通话" icon="call-outgoing" toolbar={false} bodyClassName="is-voice-call">
      <div className="host-voice-call-panel">
        {liveLabel ? (
          <div
            className={
              'host-session-live' +
              (callBusy ? ' is-running' : '') +
              (snap.status === 'error' ? ' is-error' : '')
            }
          >
            {liveLabel}
          </div>
        ) : null}
        {callBusy || snap.detail ? (
          <div className="host-voice-call-controls">
            {callBusy ? (
              <Button
                type="button"
                size="sm"
                variant="danger"
                disabled={!sid || migrating}
                onClick={() => hangupVoiceCall(sid)}
              >
                {snap.status === 'connecting' ? '取消' : '挂断'}
              </Button>
            ) : null}
            {snap.detail ? (
              <span
                className={
                  'host-voice-call-detail' + (snap.status === 'error' ? ' is-error' : '')
                }
              >
                {snap.detail}
              </span>
            ) : null}
          </div>
        ) : null}
        {!rows.length ? (
          <div className="host-voice-call-empty">
            <b>
              {callBusy ? '通话中' : snap.status === 'error' ? '通话异常' : '还没有通话'}
            </b>
            <span>
              {callBusy
                ? '说话后转写会出现在这里'
                : snap.status === 'error'
                  ? '点功能栏通话图标可重试'
                  : '点功能栏通话图标即可接通'}
            </span>
          </div>
        ) : (
          <ul
            className="host-voice-call-list"
            ref={listRef}
            onScroll={() => {
              const el = listRef.current
              if (!el) return
              stickBottom.current =
                el.scrollHeight - el.scrollTop - el.clientHeight < 48
            }}
          >
            {rows.map((row) => (
              <li
                key={row.id}
                className={
                  'host-voice-call-row is-' + (row.role === 'user' ? 'user' : 'assistant')
                }
              >
                <span className="host-voice-call-role">
                  {row.role === 'user' ? '我' : '助手'}
                </span>
                <span className="host-voice-call-text">{row.text}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </HostMetaTabShell>
  )
}
