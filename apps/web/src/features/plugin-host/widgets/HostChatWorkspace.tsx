import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { ChatThread } from '@/features/chat/ChatThread'
import { useChatSession } from '@/features/chat/session/hooks'
import {
  getPluginContributionsSnapshot,
  subscribePluginContributions,
} from '@/features/plugins/contributionHost'
import { EmptyState } from '@/shared/ui'
import type { ContentContext } from '../contentFetch'
import { HostBotImPane } from '../bot-timeline/HostBotImPane'
import {
  botIdOf,
  botSessionIdOf,
  fetchBot,
  type BotListItem,
} from '../botListApi'

/** 助手 IM 插件已装（贡献里有 bot:im）。 */
export const BOT_IM_VIEW_KEY = 'bot:im'

function useBotPluginInstalled(): boolean {
  const [ok, setOk] = useState(() =>
    getPluginContributionsSnapshot().views.some(
      (row) => row.plugin + ':' + row.id === BOT_IM_VIEW_KEY,
    ),
  )
  useEffect(() => {
    return subscribePluginContributions(() => {
      setOk(
        getPluginContributionsSnapshot().views.some(
          (row) => row.plugin + ':' + row.id === BOT_IM_VIEW_KEY,
        ),
      )
    })
  }, [])
  return ok
}

/**
 * 宿主主列：助手本尊走 HostBotImPane（会话库 botIm 历史 + WS 追加）；
 * 普通会话走 ChatThread。样式与下方 composer 共用 chat-msg。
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
  const botInstalled = useBotPluginInstalled()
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
    if (!botInstalled) {
      return (
        <div className="host-chat-thread-wrap">
          <EmptyState className="chat-placeholder">
            请安装「助手会话」插件（bot）以显示 IM
          </EmptyState>
        </div>
      )
    }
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
