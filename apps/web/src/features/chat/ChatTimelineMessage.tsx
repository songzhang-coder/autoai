import { createContext, memo, useContext, useLayoutEffect, useRef, useState } from 'react'
import { Button } from '@/shared/ui'
import type { ChatTimelineMessage } from './timelineTypes'
import { WorkspaceMentionBody } from './WorkspaceMentionBody'
import { hasWorkspaceMentions } from './workspaceMentions'

/** 所在会话的撤回动作：由 ChatThread 提供。 */
export const ChatRecallContext = createContext<() => void>(() => {})

/** 所在会话 id：用户附件按这个会话的工作区读取。 */
export const ChatSessionIdContext = createContext('')

const UserMessageBody = memo(function UserMessageBody({
  message,
  disableCollapse = false,
}: {
  message: ChatTimelineMessage
  disableCollapse?: boolean
}) {
  const bodyRef = useRef<HTMLDivElement>(null)
  const sessionId = useContext(ChatSessionIdContext)
  const [collapsible, setCollapsible] = useState(false)
  const [collapsed, setCollapsed] = useState(true)
  // 命令 / 技能卡片自带结构化布局，行数折叠会把卡片裁剪出横切线，故跳过折叠
  const isStructuredCard =
    !!message.html &&
    (message.html.includes('chat-command-card') ||
      message.html.includes('chat-skill-card'))
  const mentions = !message.html && hasWorkspaceMentions(message.text)
  const skipCollapse = disableCollapse || isStructuredCard || mentions

  useLayoutEffect(() => {
    if (skipCollapse) {
      setCollapsible(false)
      return
    }
    const el = bodyRef.current
    if (!el) return
    const lineHeight =
      Number.parseFloat(window.getComputedStyle(el).lineHeight) || 22
    setCollapsible(el.scrollHeight > lineHeight * 2 + 1)
  }, [skipCollapse, message.html, message.text])

  return (
    <>
      <div
        ref={bodyRef}
        className={
          'chat-user-body' +
          (message.html ? ' chat-slash-xml-body' : '') +
          (!skipCollapse && collapsible && collapsed ? ' is-collapsed' : '')
        }
        {...(message.html
          ? { dangerouslySetInnerHTML: { __html: message.html } }
          : {
              children: mentions ? (
                <WorkspaceMentionBody
                  sessionId={sessionId}
                  text={message.text}
                  renderText={(chunk) => <span className="chat-user-prose">{chunk}</span>}
                />
              ) : (
                message.text
              ),
            })}
      />
      {!skipCollapse && collapsible ? (
        <Button
          variant="ghost"
          size="compact"
          className="chat-user-toggle"
          onClick={() => setCollapsed((value) => !value)}
        >
          {collapsed ? '展开' : '收起'}
        </Button>
      ) : null}
    </>
  )
})

const ThinkingMessage = memo(function ThinkingMessage({
  message,
}: {
  message: ChatTimelineMessage
  detailView?: boolean
}) {
  return (
    <details
      className={
        'chat-thinking'
      }
    >
      <summary className="chat-thinking-summary">
        {message.label || '思考'}
      </summary>
      <div className="chat-thinking-body">{message.text}</div>
    </details>
  )
})

export const TimelineMessage = memo(function TimelineMessage({
  message,
  detailView = false,
}: {
  message: ChatTimelineMessage
  detailView?: boolean
}) {
  const recall = useContext(ChatRecallContext)
  if (message.type === 'thinking') {
    return <ThinkingMessage message={message} detailView={detailView} />
  }
  if (message.type === 'beat') return null

  const className =
    'chat-msg ' +
    (message.type === 'user'
      ? 'chat-msg-user'
      : message.type === 'system'
        ? 'chat-msg-system'
        : 'chat-msg-assistant') +
    (message.channelInbound ? ' chat-msg-channel-inbound' : '') +
    (message.pending ? ' chat-msg-pending-echo' : '') +
    (message.recallable ? ' chat-msg-recallable' : '')

  return (
    <div className={className}>
      {message.label ? <div className="chat-msg-label">{message.label}</div> : null}
      {message.renderAsMarkdown ? (
        <div
          className="chat-md"
          dangerouslySetInnerHTML={{ __html: message.html }}
        />
      ) : (
        <UserMessageBody message={message} disableCollapse={detailView} />
      )}
      {message.recallable ? (
        <Button variant="ghost" size="compact" className="chat-user-recall" onClick={recall}>
          撤回
        </Button>
      ) : null}
    </div>
  )
})
