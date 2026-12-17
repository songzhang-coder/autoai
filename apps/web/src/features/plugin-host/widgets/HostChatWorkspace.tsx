import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { ChatThread } from '@/features/chat/ChatThread'
import { useChatSession } from '@/features/chat/session/hooks'
import type { ContentContext } from '../contentFetch'
import { HostBotImPane } from '../bot-timeline/HostBotImPane'
import {
  botIdOf,
  botSessionIdOf,
  fetchBot,
  type BotListItem,
} from '../botListApi'

/**
 * 宿主主列：助手本尊走 HostBotImPane（会话库 botIm 历史 + WS 追加）；
 * 普通会话走 ChatThread。样式与下方 composer 共用 chat-msg。
 * 助手 IM 由宿主自带，不依赖插件商店里的 bot 插件，未配置商店时也能显示。
 */
export function HostChatWorkspace({
  sessionId,
  assistantSessionIds,
  bots,
  onBotUpdated,
  contentCtx: _contentCtx,
}: {
  sessionId: string
  assistantSessionIds?: readonly string[]
  bots?: readonly BotListItem[]
  onBotUpdated?: (bot: BotListItem) => void
  contentCtx?: ContentContext
}) {
  const sid = String(sessionId || '').trim()
  const assistantIds = assistantSessionIds || []
  const view = useChatSession(sid)
  const listed = useMemo(
    () => (bots || []).find((row) => botSessionIdOf(row) === sid) || null,
    [bots, sid],
  )
  const [bot, setBot] = useState<BotListItem | null>(listed)
  const isAssistant = !!sid && assistantIds.some((id) => String(id || '').trim() === sid)

  const live = view.turn !== 'idle'
  const sawLive = useRef(false)
  useEffect(() => {
    sawLive.current = false
  }, [sid])
  useEffect(() => {
    if (live) sawLive.current = true
  }, [live])
  useEffect(() => {
    if (!isAssistant) {
      setBot(null)
      return
    }
    if (listed) setBot(listed)
  }, [isAssistant, listed])

  const refreshId = listed ? botIdOf(listed) : bot ? botIdOf(bot) : ''
  const refreshBot = useCallback(() => {
    if (!refreshId) return Promise.resolve<BotListItem | null>(null)
    return fetchBot(refreshId)
      .then((fresh) => {
        setBot(fresh)
        onBotUpdated?.(fresh)
        return fresh
      })
      .catch(() => null)
  }, [onBotUpdated, refreshId])

  useEffect(() => {
    if (!isAssistant || live || !sawLive.current) return
    let cancelled = false
    const load = () => {
      void refreshBot().then((fresh) => {
        if (cancelled || !fresh) return
        setBot(fresh)
      })
    }
    const timers = [400, 1200, 3000].map((ms) => window.setTimeout(load, ms))
    return () => {
      cancelled = true
      for (const id of timers) window.clearTimeout(id)
    }
  }, [isAssistant, live, refreshBot])

  if (isAssistant) {
    return (
      <div className="host-chat-thread-wrap host-bot-im-embed">
        <HostBotImPane sessionId={sid} migrating={!!bot?.migrating} />
      </div>
    )
  }
  return (
    <div className="host-chat-thread-wrap">
      <ChatThread sessionId={sid} />
    </div>
  )
}
