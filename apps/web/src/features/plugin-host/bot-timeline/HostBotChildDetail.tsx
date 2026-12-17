import { useCallback, useEffect, useRef, useState } from 'react'
import { ChatThread } from '@/features/chat/ChatThread'
import { chatSessions } from '@/features/chat/session/chatSessions'
import { useChatSession } from '@/features/chat/session/hooks'
import { HostComposer } from '../widgets/HostChat'
import { postNative } from '../native'

/** 点开长任务 / 执行页签：ChatThread 看会话 transcript；可选输入走 steer。 */
export function HostBotChildDetail({
  sessionId,
  migrating = false,
  showComposer = true,
}: {
  sessionId: string
  migrating?: boolean
  /** 长任务需要纠正输入；本尊状态页签主列已有输入框时关掉。 */
  showComposer?: boolean
}) {
  const view = useChatSession(sessionId)
  const inputRef = useRef<HTMLTextAreaElement | null>(null)
  const [draft, setDraft] = useState('')
  const running = view.turn !== 'idle'
  const sid = sessionId.trim()

  // 附着完成后补拉一次 compact units；不绑 revision，避免反复整页替换。
  useEffect(() => {
    if (!sid || view.timeline.mode === 'loading') return
    void chatSessions.ensure(sid).ensureReplayHistory()
  }, [sid, view.timeline.mode])

  const send = useCallback(
    (text: string) => {
      const trimmed = text.trim()
      if (!sid || !trimmed || migrating) return
      const session = chatSessions.ensure(sid)
      if (!session.isRunning()) session.beginTurn(trimmed, { echo: false })
      postNative({ type: 'task', text: trimmed, sessionId: sid })
    },
    [migrating, sid],
  )

  return (
    <div className="host-bot-child-detail">
      <ChatThread sessionId={sid} fillViewport={false} />
      {showComposer ? (
        <div className="host-bot-child-dock">
          <div className="host-composer-card">
            <HostComposer
              sessionId={sid}
              draft={draft}
              onDraftChange={setDraft}
              onSend={send}
              inputRef={inputRef}
              placeholder={running ? '纠正这一轮' : '问点什么…'}
              lockedReason={migrating ? '工作环境迁移中，完成后可继续对话' : undefined}
            />
          </div>
        </div>
      ) : null}
    </div>
  )
}
