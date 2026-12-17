import { httpOriginForApi, parseApiList, parseApiResponse } from '@/shared/api'
import { contributionsBot, contributionsTerminal, withTerminal } from '@/features/plugins/contributionHost'

export type HelpPluginDoc = {
  name: string
  displayName: string
  markdown: string
}

export type FeedbackCategory = 'bug' | 'idea' | 'other'

export type FeedbackItem = {
  id: number
  ownerUserId: string
  category: FeedbackCategory
  title: string
  body: string
  createdAt: string
}

function apiUrl(path: string): string {
  return new URL(path, httpOriginForApi() + '/').toString()
}

/**
 * 帮助面板能否列出已装插件的用法：接口要求 bot 和 terminal。
 * 刷新页面后帮助页签先恢复，助手和工作环境稍后才就绪，这时请求只会得到「bot 必填」或「terminal 必填」。
 */
export function helpPluginDocsScopeReady(): boolean {
  return !!contributionsBot() && !!contributionsTerminal()
}

export async function fetchHelpPluginDocs(): Promise<HelpPluginDoc[]> {
  if (!helpPluginDocsScopeReady()) return []
  const res = await parseApiResponse<{ plugins?: HelpPluginDoc[] }>(
    await fetch(apiUrl(withTerminal('/api/help/docs')), { credentials: 'include' }),
  )
  const rows = Array.isArray(res.plugins) ? res.plugins : []
  return rows.map((row) => ({
    name: String(row.name || '').trim(),
    displayName: String(row.displayName || row.name || '').trim(),
    markdown: String(row.markdown || ''),
  })).filter((row) => row.name && row.markdown)
}

/** 提交反馈。 */
export async function submitFeedback(input: {
  category: FeedbackCategory
  title: string
  body: string
}): Promise<FeedbackItem> {
  return parseApiResponse<FeedbackItem>(
    await fetch(apiUrl('/api/feedback'), {
      method: 'POST',
      credentials: 'include',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify(input),
    }),
  )
}

/** 当前用户最近反馈。 */
export async function fetchMyFeedback(): Promise<FeedbackItem[]> {
  const { items } = await parseApiList<FeedbackItem>(
    await fetch(apiUrl('/api/feedback'), { credentials: 'include' }),
  )
  return items
}
